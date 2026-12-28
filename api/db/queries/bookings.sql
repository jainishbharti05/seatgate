-- name: GetBooking :many
-- One row per seat. The seats come from the hold, because a booking that could
-- not be paid gives its seats back and still has to say which they were.
SELECT b.id, b.event_id, b.status, b.total_cents, b.created_at,
       s.id AS seat_id, sec.name AS section_name, s.row_label, s.seat_number
FROM bookings b
JOIN seat_claims c ON c.hold_id = b.hold_id
JOIN seats s ON s.id = c.seat_id
JOIN sections sec ON sec.id = s.section_id
WHERE b.id = @booking_id AND b.user_id = @user_id
ORDER BY sec.position, sec.id, length(s.row_label), s.row_label, s.seat_number;
