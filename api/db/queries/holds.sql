-- The order of these statements, and why they are safe when many requests run
-- at once, is explained in docs/DATA_MODEL.md.

-- name: HoldRules :one
SELECT hold_seconds, max_seats_per_hold, max_seats_per_user FROM events WHERE id = @event_id;

-- name: CountTakenSeats :one
-- A cheap early check that takes no locks. Correctness does not depend on it.
SELECT count(*)
FROM seat_claims c
JOIN holds h ON h.id = c.hold_id
WHERE c.live
  AND c.seat_id = ANY(@seat_ids::bigint[])
  AND (h.status = 'booked' OR h.expires_at > now());

-- name: LockSeats :many
-- Everyone locks in id order, so two overlapping requests can't deadlock.
-- NOWAIT raises error 55P03 at once if another request has one of the seats.
SELECT s.id, sec.price_cents
FROM seats s
JOIN sections sec ON sec.id = s.section_id
WHERE s.event_id = @event_id
  AND s.id = ANY(@seat_ids::bigint[])
ORDER BY s.id
FOR NO KEY UPDATE OF s NOWAIT;

-- name: ExpireStaleHoldsForRequest :one
-- Ends expired holds that are in the way: those on the requested seats, and
-- the user's own. This is why a late sweep never blocks a sale.
WITH stale AS (
    SELECT h.id
    FROM holds h
    WHERE h.status IN ('active', 'paying')
      AND h.expires_at <= now()
      AND h.id IN (
          SELECT c.hold_id FROM seat_claims c
          WHERE c.live AND c.seat_id = ANY(@seat_ids::bigint[])
          UNION ALL
          SELECT o.id FROM holds o
          WHERE o.event_id = @event_id AND o.user_id = @user_id
            AND o.status IN ('active', 'paying')
      )
    ORDER BY h.id
    FOR UPDATE
), expired AS (
    UPDATE holds h SET status = 'expired', closed_at = now()
    FROM stale WHERE h.id = stale.id
    RETURNING h.id
), freed AS (
    UPDATE seat_claims c SET live = false
    FROM expired e WHERE c.hold_id = e.id AND c.live
    RETURNING c.seat_id
), cancel AS (
    UPDATE payments p SET status = 'cancel_pending', next_attempt_at = now(), updated_at = now()
    FROM expired e WHERE p.hold_id = e.id AND p.status IN ('creating', 'requires_payment')
    RETURNING p.id
)
SELECT count(*) FROM expired;

-- name: InsertHold :many
-- No row means the user already has an open hold for this event.
INSERT INTO holds (event_id, user_id, total_cents, expires_at)
VALUES (@event_id, @user_id, @total_cents, now() + make_interval(secs => @hold_seconds::int))
ON CONFLICT (event_id, user_id) WHERE status IN ('active', 'paying') DO NOTHING
RETURNING id, status, expires_at;

-- name: CountBookedSeats :one
-- The seats of an event that someone has bought. It has to run after InsertHold,
-- see docs/DATA_MODEL.md. A booking counts from the moment the card is accepted.
SELECT count(*)
FROM bookings b JOIN booking_seats bs ON bs.booking_id = b.id
WHERE b.user_id = @user_id AND b.event_id = @event_id
  AND b.status IN ('pending_capture', 'confirmed');

-- name: InsertSeatClaims :execrows
-- Fewer rows than seats means one of them is taken. Roll back everything.
INSERT INTO seat_claims (hold_id, seat_id)
SELECT @hold_id::uuid, unnest(@seat_ids::bigint[])
ON CONFLICT (seat_id) WHERE live DO NOTHING;

-- name: ReleaseHold :one
WITH released AS (
    UPDATE holds h SET status = 'released', closed_at = now()
    WHERE h.id = @hold_id AND h.user_id = @user_id AND h.status IN ('active', 'paying')
    RETURNING h.id
), freed AS (
    UPDATE seat_claims c SET live = false
    FROM released r WHERE c.hold_id = r.id AND c.live
    RETURNING c.seat_id
), cancel AS (
    UPDATE payments p SET status = 'cancel_pending', next_attempt_at = now(), updated_at = now()
    FROM released r WHERE p.hold_id = r.id AND p.status IN ('creating', 'requires_payment')
    RETURNING p.id
)
SELECT count(*) FROM released;

-- name: HoldStatus :one
SELECT status FROM holds WHERE id = @hold_id AND user_id = @user_id;

-- name: OpenHoldID :one
SELECT id FROM holds
WHERE event_id = @event_id AND user_id = @user_id AND status IN ('active', 'paying');

-- name: GetHold :one
-- Like the seat map, this shows an expired hold as expired before it is swept,
-- but not one that is being paid for, because until then the payment can win.
SELECT h.id, h.event_id, h.total_cents, h.expires_at,
       (CASE WHEN h.status = 'active' AND h.expires_at <= now() THEN 'expired'
             ELSE h.status END)::text AS status,
       ARRAY(SELECT c.seat_id FROM seat_claims c WHERE c.hold_id = h.id ORDER BY c.seat_id)::bigint[] AS seat_ids,
       b.id AS booking_id, b.status AS booking_status
FROM holds h
LEFT JOIN bookings b ON b.hold_id = h.id
WHERE h.id = @hold_id AND h.user_id = @user_id;

-- name: SweepExpiredHolds :one
-- SKIP LOCKED lets several workers sweep at once, and leaves alone a hold that
-- is being paid for at this moment.
WITH stale AS (
    SELECT h.id
    FROM holds h
    WHERE h.status IN ('active', 'paying') AND h.expires_at <= now()
    ORDER BY h.expires_at
    LIMIT @batch_size
    FOR UPDATE SKIP LOCKED
), expired AS (
    UPDATE holds h SET status = 'expired', closed_at = now()
    FROM stale WHERE h.id = stale.id
    RETURNING h.id
), freed AS (
    UPDATE seat_claims c SET live = false
    FROM expired e WHERE c.hold_id = e.id AND c.live
    RETURNING c.seat_id
), cancel AS (
    UPDATE payments p SET status = 'cancel_pending', next_attempt_at = now(), updated_at = now()
    FROM expired e WHERE p.hold_id = e.id AND p.status IN ('creating', 'requires_payment')
    RETURNING p.id
)
SELECT count(*) FROM expired;
