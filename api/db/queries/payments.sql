-- docs/DATA_MODEL.md explains why these are safe when many run at once.
-- Everyone locks holds before payments.

-- name: StartPayment :many
-- No row means the hold is not active. A hold enters 'paying' only once, so
-- its time is extended only once.
UPDATE holds h
SET status = 'paying', expires_at = now() + make_interval(secs => e.payment_seconds)
FROM events e
WHERE h.id = @hold_id AND h.user_id = @user_id AND e.id = h.event_id
  AND h.status = 'active' AND h.expires_at > now()
RETURNING h.id, h.total_cents, h.expires_at;

-- name: InsertPayment :one
-- The api calls Stripe right after this. If it dies first, the worker takes
-- over after 15 seconds.
INSERT INTO payments (hold_id, amount_cents, currency, next_attempt_at)
VALUES (@hold_id, @amount_cents, 'usd', now() + interval '15 seconds')
RETURNING id;

-- name: GetPayment :one
SELECT * FROM payments WHERE id = @id;

-- name: PaymentIDByHold :one
SELECT id FROM payments WHERE hold_id = @hold_id;

-- name: SetPaymentCreated :execrows
UPDATE payments
SET provider_ref = @provider_ref, status = 'requires_payment', updated_at = now()
WHERE id = @id AND status = 'creating';

-- name: CancelLatePayment :execrows
-- The hold ended while Stripe was creating the PaymentIntent. The worker may
-- already have marked the payment canceled, because there was nothing to cancel.
UPDATE payments
SET provider_ref = @provider_ref, status = 'cancel_pending', next_attempt_at = now(), updated_at = now()
WHERE id = @id AND provider_ref IS NULL AND status IN ('cancel_pending', 'canceled');

-- name: LockHoldForPayment :one
SELECT h.id, h.status, h.user_id, h.total_cents, p.id AS payment_id
FROM payments p JOIN holds h ON h.id = p.hold_id
WHERE p.provider_ref = @provider_ref
FOR UPDATE OF h;

-- name: BookHold :one
WITH booked AS (
    UPDATE holds h SET status = 'booked', closed_at = now()
    WHERE h.id = @hold_id AND h.status = 'paying'
    RETURNING h.id, h.event_id, h.user_id, h.total_cents
), booking AS (
    INSERT INTO bookings (hold_id, event_id, user_id, total_cents)
    SELECT b.id, b.event_id, b.user_id, b.total_cents FROM booked b
    RETURNING id
), pay AS (
    UPDATE payments p SET status = 'capture_pending', next_attempt_at = now(), updated_at = now()
    FROM booked b WHERE p.hold_id = b.id
    RETURNING p.id
)
SELECT id FROM booking;

-- name: InsertBookingSeats :execrows
INSERT INTO booking_seats (seat_id, booking_id)
SELECT c.seat_id, @booking_id::uuid
FROM seat_claims c
WHERE c.hold_id = @hold_id AND c.live;

-- name: MarkCancelPending :execrows
UPDATE payments SET status = 'cancel_pending', next_attempt_at = now(), updated_at = now()
WHERE hold_id = @hold_id AND status IN ('creating', 'requires_payment');

-- name: LeasePaymentWork :many
-- A worker that dies loses its rows to another one when the lease runs out.
UPDATE payments p
SET attempts = p.attempts + 1, next_attempt_at = now() + interval '30 seconds', updated_at = now()
WHERE p.id IN (
    SELECT q.id FROM payments q
    WHERE q.status IN ('creating', 'requires_payment', 'capture_pending', 'cancel_pending', 'refund_pending')
      AND q.next_attempt_at <= now()
    ORDER BY q.next_attempt_at
    LIMIT @batch_size
    FOR UPDATE SKIP LOCKED
)
RETURNING p.*;

-- name: RecordPaymentFailure :exec
-- Tries again in 5 seconds instead of waiting for the lease to run out. It
-- changes nothing if the payment has moved on in the meantime.
UPDATE payments
SET last_error = @last_error,
    key_version = @key_version,
    next_attempt_at = now() + interval '5 seconds',
    updated_at = now()
WHERE id = @id AND status = @status AND key_version <= @key_version;

-- name: MarkCaptured :many
-- Returns the booking that is now confirmed, with a ticket for each of its seats.
-- No row means that someone else was faster.
WITH paid AS (
    UPDATE payments p SET status = 'captured', updated_at = now()
    WHERE p.id = @id AND p.status = 'capture_pending'
    RETURNING p.hold_id
), confirmed AS (
    UPDATE bookings b SET status = 'confirmed'
    FROM paid WHERE b.hold_id = paid.hold_id AND b.status = 'pending_capture'
    RETURNING b.id
), printed AS (
    INSERT INTO tickets (booking_id, seat_id)
    SELECT confirmed.id, bs.seat_id FROM confirmed JOIN booking_seats bs ON bs.booking_id = confirmed.id
)
SELECT id FROM confirmed;

-- name: MarkCanceled :execrows
UPDATE payments SET status = 'canceled', updated_at = now()
WHERE id = @id AND status = 'cancel_pending';

-- name: MarkRefundPending :execrows
UPDATE payments SET status = 'refund_pending', next_attempt_at = now(), updated_at = now()
WHERE id = @id AND status = 'cancel_pending';

-- name: PaymentOfIntent :one
-- For the audit. A PaymentIntent belongs to the payment that stores its id, or
-- else to the one in its metadata.
SELECT p.id, p.status, p.provider_ref
FROM payments p
WHERE p.provider_ref = @provider_ref OR p.id = sqlc.narg(payment_id)::uuid
ORDER BY (p.provider_ref = @provider_ref) IS TRUE DESC
LIMIT 1;

-- name: RefundUnbooked :execrows
-- Only for a payment that is finished, because the worker still decides about
-- the others.
UPDATE payments p SET status = 'refund_pending', next_attempt_at = now(), updated_at = now()
WHERE p.id = @id AND p.status IN ('captured', 'canceled', 'failed')
  AND NOT EXISTS (SELECT 1 FROM bookings b WHERE b.hold_id = p.hold_id AND b.status = 'confirmed');

-- name: MarkRefunded :execrows
UPDATE payments SET status = 'refunded', updated_at = now()
WHERE id = @id AND status = 'refund_pending';

-- name: LockHold :one
SELECT id FROM holds WHERE id = @hold_id FOR UPDATE;

-- name: FailCapture :one
-- The money can't be taken, so the seats go back on sale. The caller has
-- locked the hold.
WITH failed AS (
    UPDATE payments p SET status = 'failed', last_error = @last_error, updated_at = now()
    WHERE p.id = @id AND p.status = 'capture_pending'
    RETURNING p.hold_id
), booking AS (
    UPDATE bookings b SET status = 'capture_failed'
    FROM failed f WHERE b.hold_id = f.hold_id AND b.status = 'pending_capture'
    RETURNING b.id
), unsold AS (
    DELETE FROM booking_seats bs USING booking b WHERE bs.booking_id = b.id
    RETURNING bs.seat_id
), freed AS (
    UPDATE seat_claims c SET live = false
    FROM failed f WHERE c.hold_id = f.hold_id AND c.live
    RETURNING c.seat_id
), released AS (
    UPDATE holds h SET status = 'released', closed_at = now()
    FROM failed f WHERE h.id = f.hold_id AND h.status = 'booked'
    RETURNING h.id
)
SELECT count(*) FROM released;
