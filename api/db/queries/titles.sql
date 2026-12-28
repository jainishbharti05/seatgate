-- name: ListTitles :many
-- What can still be seen, soonest first.
SELECT t.*
FROM titles t
JOIN (
    SELECT title_id, min(starts_at) AS next_start
    FROM events WHERE starts_at > now()
    GROUP BY title_id
) upcoming ON upcoming.title_id = t.id
ORDER BY upcoming.next_start, t.name, t.id;

-- name: GetTitle :one
SELECT * FROM titles WHERE id = @title_id;

-- name: UpcomingShowtimes :many
-- Sorted so that the showtimes of one venue follow each other.
SELECT e.id AS event_id, e.starts_at, e.sale_starts_at,
       v.id AS venue_id, v.name AS venue_name, v.city, v.address
FROM events e
JOIN venues v ON v.id = e.venue_id
WHERE e.title_id = @title_id AND e.starts_at > now()
ORDER BY v.city, v.name, v.id, e.starts_at, e.id;

-- name: TitleByName :one
-- Returns the title with this name, and adds it first if there is none. The
-- update changes nothing. Without it, an existing row would not be returned.
INSERT INTO titles (name, category) VALUES (@name, @category)
ON CONFLICT (category, lower(name)) DO UPDATE SET name = titles.name
RETURNING id;

-- name: VenueByName :one
-- The same for a venue.
INSERT INTO venues (name, city) VALUES (@name, @city)
ON CONFLICT (lower(city), lower(name)) DO UPDATE SET name = venues.name
RETURNING id;
