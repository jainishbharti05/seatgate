-- name: UserBookings :many
-- What someone has bought, or only one booking if there is an id. The newest
-- comes first. There is one row per seat. The seats come from the hold, because a
-- booking that could not be paid gives its seats back and still has to say which
-- they were. Only a confirmed booking has tickets.
SELECT b.id, b.status, b.total_cents, b.created_at, b.canceled_at, p.status AS payment_status,
       sqlc.embed(e), t.name, t.category, t.artwork, t.tmdb_id, t.poster_key, v.name AS venue, v.city, v.time_zone,
       s.id AS seat_id, sec.name AS section_name, s.row_label, s.seat_number, k.id AS ticket_id
FROM bookings b
JOIN events e ON e.id = b.event_id
JOIN titles t ON t.id = e.title_id
JOIN venues v ON v.id = e.venue_id
JOIN seat_claims c ON c.hold_id = b.hold_id
JOIN seats s ON s.id = c.seat_id
JOIN sections sec ON sec.id = s.section_id
LEFT JOIN payments p ON p.hold_id = b.hold_id
LEFT JOIN tickets k ON k.booking_id = b.id AND k.seat_id = s.id
WHERE b.user_id = @user_id AND (sqlc.narg(booking_id)::uuid IS NULL OR b.id = sqlc.narg(booking_id))
ORDER BY b.created_at DESC, b.id, sec.position, sec.id, length(s.row_label), s.row_label, s.seat_number;

-- name: BookingBuyer :one
SELECT u.id, u.email FROM bookings b JOIN users u ON u.id = b.user_id WHERE b.id = @booking_id;

-- The next four run in this order in one transaction. docs/DATA_MODEL.md
-- explains them.

-- name: LockHoldOfBooking :one
SELECT h.id FROM bookings b JOIN holds h ON h.id = b.hold_id
WHERE b.id = @booking_id AND b.user_id = @user_id
FOR UPDATE OF h;

-- name: BookingToCancel :one
-- A statement of its own, because the one above may have waited. It would still
-- show the booking as it was before the wait.
SELECT b.status,
       (SELECT count(*) FROM booking_seats bs WHERE bs.booking_id = b.id) AS seats,
       (now() + make_interval(secs => @notice_seconds) <= e.starts_at)::boolean AS in_time
FROM bookings b JOIN events e ON e.id = b.event_id
WHERE b.id = @booking_id;

-- name: DeleteUnusedTickets :execrows
-- If a gate is scanning a ticket right now, this waits and then doesn't count it.
-- If this comes first, the gate finds no ticket.
DELETE FROM tickets WHERE booking_id = @booking_id AND used_at IS NULL;

-- name: CancelBooking :one
-- Sample bookings have no payment, and then there is nothing to refund.
WITH canceled AS (
    UPDATE bookings b SET status = 'canceled', canceled_at = now()
    WHERE b.id = @booking_id AND b.status = 'confirmed'
    RETURNING b.id, b.hold_id
), unsold AS (
    UPDATE booking_seats bs SET live = false
    FROM canceled c WHERE bs.booking_id = c.id
), freed AS (
    UPDATE seat_claims sc SET live = false
    FROM canceled c WHERE sc.hold_id = c.hold_id
), released AS (
    UPDATE holds h SET status = 'released', closed_at = now()
    FROM canceled c WHERE h.id = c.hold_id AND h.status = 'booked'
    RETURNING h.id
), refund AS (
    UPDATE payments p SET status = 'refund_pending', next_attempt_at = now(), updated_at = now()
    FROM canceled c WHERE p.hold_id = c.hold_id AND p.status = 'captured'
)
SELECT count(*) FROM released;
