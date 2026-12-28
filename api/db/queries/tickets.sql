-- name: UseTicket :exec
-- Marks a ticket as used, if nobody has used it yet. Scans of one ticket at the
-- same moment wait for each other on its row. Postgres then checks the condition
-- again for each one, and used_at is no longer NULL. So one scan at most changes
-- the row, and ScannedTicket says which.
UPDATE tickets t SET used_at = now(), scan_id = @scan_id::uuid
FROM bookings b
WHERE t.id = @ticket_id AND t.used_at IS NULL
  AND b.id = t.booking_id AND b.status = 'confirmed' AND b.event_id = @event_id;

-- name: ScannedTicket :one
SELECT t.used_at, t.scan_id, b.event_id, sec.name AS section_name, s.row_label, s.seat_number
FROM tickets t
JOIN bookings b ON b.id = t.booking_id
JOIN seats s ON s.id = t.seat_id
JOIN sections sec ON sec.id = s.section_id
WHERE t.id = @ticket_id AND b.status = 'confirmed';
