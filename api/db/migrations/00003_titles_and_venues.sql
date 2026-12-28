-- An event becomes one showtime of a title at a venue. It keeps its id, seats,
-- prices and queue, so holds, payments and the waiting room don't change.

-- +goose Up
CREATE TABLE titles (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name             text NOT NULL,
    category         text NOT NULL CHECK (category IN ('movie', 'concert', 'comedy', 'theatre', 'sport')),
    description      text NOT NULL DEFAULT '',
    languages        text[] NOT NULL DEFAULT '{}',
    duration_minutes integer CHECK (duration_minutes > 0), -- NULL means not known
    min_age          integer NOT NULL DEFAULT 0 CHECK (min_age BETWEEN 0 AND 21), -- 0 means everyone
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX titles_name_key ON titles (category, lower(name));

CREATE TABLE venues (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL,
    city       text NOT NULL,
    address    text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX venues_name_key ON venues (lower(city), lower(name));

ALTER TABLE events
    ADD COLUMN title_id uuid REFERENCES titles (id),
    ADD COLUMN venue_id uuid REFERENCES venues (id);

-- Older events don't say what they are or where. Only local databases have any,
-- so a guess is good enough.
INSERT INTO titles (name, category)
SELECT DISTINCT ON (lower(name)) name, 'concert' FROM events ORDER BY lower(name), created_at, id;
INSERT INTO venues (name, city)
SELECT DISTINCT ON (lower(venue)) venue, 'Mumbai' FROM events ORDER BY lower(venue), created_at, id;
UPDATE events e SET title_id = t.id, venue_id = v.id
FROM titles t, venues v
WHERE lower(t.name) = lower(e.name) AND lower(v.name) = lower(e.venue);

ALTER TABLE events
    ALTER COLUMN title_id SET NOT NULL,
    ALTER COLUMN venue_id SET NOT NULL,
    DROP COLUMN name,
    DROP COLUMN venue;
CREATE INDEX events_title_idx ON events (title_id, starts_at);

-- +goose Down
ALTER TABLE events ADD COLUMN name text, ADD COLUMN venue text;
UPDATE events e SET name = t.name, venue = v.name
FROM titles t, venues v
WHERE t.id = e.title_id AND v.id = e.venue_id;
ALTER TABLE events
    ALTER COLUMN name SET NOT NULL,
    ALTER COLUMN venue SET NOT NULL,
    DROP COLUMN title_id,
    DROP COLUMN venue_id;
DROP TABLE venues;
DROP TABLE titles;
