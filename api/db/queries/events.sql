-- name: EventExists :one
SELECT EXISTS (SELECT 1 FROM events WHERE id = @event_id);

-- name: ListEvents :many
SELECT sqlc.embed(e), t.name, t.category, t.artwork, t.tmdb_id, t.poster_key, v.name AS venue, v.city, v.time_zone
FROM events e
JOIN titles t ON t.id = e.title_id
JOIN venues v ON v.id = e.venue_id
ORDER BY e.starts_at, e.id;

-- name: GetEvent :one
SELECT sqlc.embed(e), t.name, t.category, t.artwork, t.tmdb_id, t.poster_key, v.name AS venue, v.city, v.time_zone
FROM events e
JOIN titles t ON t.id = e.title_id
JOIN venues v ON v.id = e.venue_id
WHERE e.id = @event_id;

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

-- name: SeatStates :many
-- Only what changes during a sale, for the live seat map. The states are the
-- same as in SeatMap.
SELECT s.id AS seat_id,
       (CASE WHEN h.status = 'booked' THEN 'sold'
             WHEN h.expires_at > now() THEN 'held'
             ELSE 'available' END)::text AS state
FROM seats s
LEFT JOIN seat_claims c ON c.seat_id = s.id AND c.live
LEFT JOIN holds h ON h.id = c.hold_id
WHERE s.event_id = @event_id
ORDER BY s.id;

-- name: OpenQueues :many
-- The events that people can be waiting for.
SELECT id, starts_at, sale_starts_at, admit_per_minute
FROM events
WHERE lobby_opens_at <= now() AND starts_at > now()
ORDER BY sale_starts_at, id;

-- name: InsertEvent :execrows
-- Inserts nothing if the id exists, so that sending an event twice is safe.
INSERT INTO events (id, title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
VALUES (@id, @title_id, @venue_id, @starts_at, @lobby_opens_at, @sale_starts_at, @admit_per_minute)
ON CONFLICT (id) DO NOTHING;

-- name: InsertSection :exec
-- A section with all its seats. Rows are A to Z and then AA, AB and so on,
-- which is enough for 702.
WITH section AS (
    INSERT INTO sections (event_id, name, price_cents, position)
    VALUES (@event_id, @name, @price_cents, @position)
    RETURNING id, event_id
)
INSERT INTO seats (event_id, section_id, row_label, seat_number)
SELECT section.event_id, section.id,
       CASE WHEN r.n > 26 THEN chr(64 + (r.n - 1) / 26) ELSE '' END || chr(65 + (r.n - 1) % 26),
       seat.n
FROM section
CROSS JOIN generate_series(1, @row_count::integer) AS r (n)
CROSS JOIN generate_series(1, @seats_per_row::integer) AS seat (n)
ORDER BY r.n, seat.n;

-- name: SetAdmissionRate :execrows
UPDATE events SET admit_per_minute = @admit_per_minute WHERE id = @event_id;

-- name: EventSales :one
-- Counts seats by the same rules as SeatMap. A booking counts as revenue once
-- its payment is captured.
SELECT e.admit_per_minute,
       count(s.id) FILTER (WHERE h.status = 'booked') AS sold,
       count(s.id) FILTER (WHERE h.status <> 'booked' AND h.expires_at > now()) AS held,
       count(s.id) AS seats,
       (SELECT coalesce(sum(b.total_cents), 0) FROM bookings b
        WHERE b.event_id = e.id AND b.status = 'confirmed')::bigint AS revenue_cents
FROM events e
LEFT JOIN seats s ON s.event_id = e.id
LEFT JOIN seat_claims c ON c.seat_id = s.id AND c.live
LEFT JOIN holds h ON h.id = c.hold_id
WHERE e.id = @event_id
GROUP BY e.id;
