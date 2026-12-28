-- Each of these must return no rows, always. Tests run them after every load.

-- name: AuditSeatsSoldTwice :many
SELECT bs.seat_id, count(*) AS times_sold
FROM booking_seats bs JOIN bookings b ON b.id = bs.booking_id
WHERE b.status IN ('pending_capture', 'confirmed')
GROUP BY bs.seat_id HAVING count(*) > 1;

-- name: AuditClaimDrift :many
SELECT c.hold_id, c.seat_id, c.live, h.status
FROM seat_claims c JOIN holds h ON h.id = c.hold_id
WHERE c.live <> (h.status IN ('active', 'paying', 'booked'));

-- name: AuditBookingMismatch :many
-- A booking has the seats of its hold for as long as it is valid, and then none.
SELECT b.id, b.hold_id
FROM bookings b JOIN holds h ON h.id = b.hold_id
WHERE (b.status IN ('pending_capture', 'confirmed')) <> (h.status = 'booked')
   OR (SELECT count(*) FROM booking_seats bs WHERE bs.booking_id = b.id AND bs.live)
   <> (SELECT count(*) FROM seat_claims c WHERE c.hold_id = b.hold_id AND c.live);

-- name: AuditCapturedWithoutBooking :many
SELECT p.id, p.provider_ref
FROM payments p LEFT JOIN bookings b ON b.hold_id = p.hold_id AND b.status = 'confirmed'
WHERE p.status = 'captured' AND b.id IS NULL;

-- name: AuditTicketMismatch :many
-- A confirmed booking has one ticket for each of its seats, and no other has any.
SELECT coalesce(bs.booking_id, t.booking_id)::uuid AS booking_id, coalesce(bs.seat_id, t.seat_id)::bigint AS seat_id
FROM (
    SELECT s.booking_id, s.seat_id
    FROM booking_seats s JOIN bookings b ON b.id = s.booking_id
    WHERE b.status = 'confirmed'
) bs
FULL JOIN tickets t ON t.booking_id = bs.booking_id AND t.seat_id = bs.seat_id
WHERE bs.seat_id IS NULL OR t.id IS NULL;
