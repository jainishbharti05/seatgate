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
SELECT b.id, b.hold_id
FROM bookings b
WHERE b.status IN ('pending_capture', 'confirmed')
  AND (SELECT count(*) FROM booking_seats bs WHERE bs.booking_id = b.id)
   <> (SELECT count(*) FROM seat_claims c WHERE c.hold_id = b.hold_id AND c.live);

-- name: AuditCapturedWithoutBooking :many
SELECT p.id, p.provider_ref
FROM payments p LEFT JOIN bookings b ON b.hold_id = p.hold_id AND b.status = 'confirmed'
WHERE p.status = 'captured' AND b.id IS NULL;
