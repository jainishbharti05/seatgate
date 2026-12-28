-- Films that `make import-movies` copies from TMDB, with their posters.

-- +goose Up
ALTER TABLE titles
    ADD COLUMN tmdb_id         integer,     -- NULL means it isn't from TMDB
    ADD COLUMN tmdb_fetched_at timestamptz, -- TMDB allows us to keep its data for six months
    ADD COLUMN poster_key      text NOT NULL DEFAULT '', -- changes with the picture, empty means no poster
    ALTER COLUMN min_age DROP NOT NULL;     -- NULL means not known
CREATE UNIQUE INDEX titles_tmdb_id_key ON titles (tmdb_id);

-- Two films can share a name, for example a remake. TMDB tells them apart.
DROP INDEX titles_name_key;
CREATE UNIQUE INDEX titles_name_key ON titles (category, lower(name)) WHERE tmdb_id IS NULL;

-- Apart from titles, so that reading the list doesn't read the pictures.
CREATE TABLE posters (
    title_id   uuid PRIMARY KEY REFERENCES titles (id) ON DELETE CASCADE,
    media_type text NOT NULL,
    image      bytea NOT NULL
);

-- +goose Down
DROP TABLE posters;
DROP INDEX titles_name_key;
UPDATE titles SET name = name || ' (TMDB ' || tmdb_id || ')' WHERE tmdb_id IS NOT NULL;
CREATE UNIQUE INDEX titles_name_key ON titles (category, lower(name));
UPDATE titles SET min_age = 0 WHERE min_age IS NULL;
ALTER TABLE titles
    ALTER COLUMN min_age SET NOT NULL,
    DROP COLUMN poster_key,
    DROP COLUMN tmdb_fetched_at,
    DROP COLUMN tmdb_id;
