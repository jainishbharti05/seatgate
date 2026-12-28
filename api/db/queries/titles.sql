-- name: ListShowtimes :many
-- Every showtime to come with its title, its lowest price and how much of it is
-- sold, soonest first. It counts seats by the same rules as SeatMap. That is too
-- much work for each visitor, so title.Service keeps the result for a while.
SELECT sqlc.embed(t), e.id AS event_id, e.starts_at, e.sale_starts_at,
       v.name AS venue, v.city, v.time_zone,
       p.from_cents::bigint AS from_cents, n.seats, n.sold
FROM events e
JOIN titles t ON t.id = e.title_id
JOIN venues v ON v.id = e.venue_id
CROSS JOIN LATERAL (SELECT min(price_cents) AS from_cents FROM sections WHERE event_id = e.id) p
CROSS JOIN LATERAL (
    SELECT count(*) AS seats, count(h.id) AS sold
    FROM seats s
    LEFT JOIN seat_claims c ON c.seat_id = s.id AND c.live
    LEFT JOIN holds h ON h.id = c.hold_id AND h.status = 'booked'
    WHERE s.event_id = e.id
) n
WHERE e.starts_at > now() AND n.seats > 0
ORDER BY e.starts_at, t.name, e.id;

-- name: GetTitle :one
SELECT * FROM titles WHERE id = @title_id;

-- name: UpcomingShowtimes :many
-- Sorted so that the showtimes of one venue follow each other. An event without
-- sections has nothing to sell and is left out, as in ListShowtimes.
SELECT e.id AS event_id, e.starts_at, e.sale_starts_at, p.from_cents::bigint AS from_cents,
       v.id AS venue_id, v.name AS venue_name, v.city, v.address, v.time_zone
FROM events e
JOIN venues v ON v.id = e.venue_id
CROSS JOIN LATERAL (SELECT min(price_cents) AS from_cents FROM sections WHERE event_id = e.id) p
WHERE e.title_id = @title_id AND e.starts_at > now() AND p.from_cents IS NOT NULL
ORDER BY v.city, v.name, v.id, e.starts_at, e.id;

-- name: TitleByName :one
-- Returns the title with this name, and adds it first if there is none. The
-- update changes nothing. Without it, an existing row would not be returned.
INSERT INTO titles (name, category, description, languages, duration_minutes, min_age)
VALUES (@name, @category, @description, @languages, sqlc.narg(duration_minutes), @min_age)
ON CONFLICT (category, lower(name)) DO UPDATE SET name = titles.name
RETURNING id;

-- name: VenueByName :one
-- The same for a venue.
INSERT INTO venues (name, city, address, time_zone) VALUES (@name, @city, @address, @time_zone)
ON CONFLICT (lower(city), lower(name)) DO UPDATE SET name = venues.name
RETURNING id;
