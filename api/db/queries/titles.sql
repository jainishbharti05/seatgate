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
-- Returns the title with this name, and adds it first if there is none. Imported
-- films can share a name, and then one that isn't imported or else the newest
-- counts. The update changes nothing. Without it, a row that someone else adds
-- at the same moment would not be returned.
WITH found AS (
    SELECT t.id FROM titles t
    WHERE t.category = @category AND lower(t.name) = lower(@name)
    ORDER BY t.tmdb_id DESC NULLS FIRST
    LIMIT 1
), added AS (
    INSERT INTO titles (name, category, description, languages, duration_minutes, min_age)
    SELECT @name, @category, @description, @languages, sqlc.narg(duration_minutes), sqlc.narg(min_age)
    WHERE NOT EXISTS (SELECT 1 FROM found)
    ON CONFLICT (category, lower(name)) WHERE tmdb_id IS NULL DO UPDATE SET name = titles.name
    RETURNING id
)
SELECT f.id FROM found f UNION ALL SELECT a.id FROM added a;

-- name: VenueByName :one
-- The same for a venue.
INSERT INTO venues (name, city, address, time_zone) VALUES (@name, @city, @address, @time_zone)
ON CONFLICT (lower(city), lower(name)) DO UPDATE SET name = venues.name
RETURNING id;

-- name: SaveFilm :one
-- Adds a film from TMDB or brings it up to date. Until the transaction ends,
-- another import of the same film waits here.
INSERT INTO titles (tmdb_id, tmdb_fetched_at, category, name, description, languages, duration_minutes, min_age, poster_key)
VALUES (@tmdb_id::integer, now(), 'movie', @name, @description, @languages, sqlc.narg(duration_minutes), sqlc.narg(min_age), @poster_key)
ON CONFLICT (tmdb_id) DO UPDATE
SET tmdb_fetched_at = excluded.tmdb_fetched_at, name = excluded.name, description = excluded.description,
    languages = excluded.languages, duration_minutes = excluded.duration_minutes, min_age = excluded.min_age,
    poster_key = excluded.poster_key
RETURNING id;

-- name: SavePoster :exec
INSERT INTO posters (title_id, media_type, image) VALUES (@title_id, @media_type, @image)
ON CONFLICT (title_id) DO UPDATE SET media_type = excluded.media_type, image = excluded.image;

-- name: DeletePoster :exec
DELETE FROM posters WHERE title_id = @title_id;

-- name: GetPoster :one
SELECT media_type, image FROM posters WHERE title_id = @title_id;

-- name: ShowtimeExists :one
SELECT EXISTS (SELECT 1 FROM events WHERE title_id = @title_id AND venue_id = @venue_id AND starts_at = @starts_at);

-- name: ForgetOldFilms :execrows
-- Ten days before the six months that TMDB allows. The name and the id stay,
-- because bookings refer to them.
WITH old_posters AS (
    DELETE FROM posters p USING titles t
    WHERE t.id = p.title_id AND t.tmdb_fetched_at < now() - interval '170 days'
)
UPDATE titles
SET tmdb_fetched_at = NULL, description = '', languages = '{}', duration_minutes = NULL, min_age = NULL, poster_key = ''
WHERE tmdb_fetched_at < now() - interval '170 days';
