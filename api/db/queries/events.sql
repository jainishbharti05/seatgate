-- name: EventExists :one
SELECT EXISTS (SELECT 1 FROM events WHERE id = @event_id);

-- name: ListEvents :many
SELECT * FROM events ORDER BY starts_at, id;

-- name: GetEvent :one
SELECT * FROM events WHERE id = @event_id;

-- name: SeatMap :many
-- Every seat of an event with its section and current state, in display order.
-- An expired hold that has not been swept yet counts as available.
-- Rows sort A to Z and then AA, which plain text order would put after A.
SELECT sec.id AS section_id,
       sec.name AS section_name,
       sec.price_cents,
       s.row_label,
       s.id AS seat_id,
       s.seat_number,
       (CASE WHEN h.status = 'booked' THEN 'sold'
             WHEN h.expires_at > now() THEN 'held'
             ELSE 'available' END)::text AS state
FROM seats s
JOIN sections sec ON sec.id = s.section_id
LEFT JOIN seat_claims c ON c.seat_id = s.id AND c.live
LEFT JOIN holds h ON h.id = c.hold_id
WHERE s.event_id = @event_id
ORDER BY sec.position, sec.id, length(s.row_label), s.row_label, s.seat_number;
