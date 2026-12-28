-- name: UserBookings :many
-- What someone has bought, or only one booking if there is an id. The newest
-- comes first. There is one row per seat. The seats come from the hold, because a
-- booking that could not be paid gives its seats back and still has to say which
-- they were. It also has no tickets, and neither has one that is not paid yet.
SELECT b.id, b.status, b.total_cents, b.created_at,
       sqlc.embed(e), t.name, t.category, t.artwork, t.tmdb_id, t.poster_key, v.name AS venue, v.city, v.time_zone,
       s.id AS seat_id, sec.name AS section_name, s.row_label, s.seat_number, k.id AS ticket_id
FROM bookings b
JOIN events e ON e.id = b.event_id
JOIN titles t ON t.id = e.title_id
JOIN venues v ON v.id = e.venue_id
JOIN seat_claims c ON c.hold_id = b.hold_id
JOIN seats s ON s.id = c.seat_id
JOIN sections sec ON sec.id = s.section_id
LEFT JOIN tickets k ON k.booking_id = b.id AND k.seat_id = s.id
WHERE b.user_id = @user_id AND (sqlc.narg(booking_id)::uuid IS NULL OR b.id = sqlc.narg(booking_id))
ORDER BY b.created_at DESC, b.id, sec.position, sec.id, length(s.row_label), s.row_label, s.seat_number;

-- name: BookingBuyer :one
SELECT u.id, u.email FROM bookings b JOIN users u ON u.id = b.user_id WHERE b.id = @booking_id;
