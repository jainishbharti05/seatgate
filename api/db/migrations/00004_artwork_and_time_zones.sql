-- +goose Up
-- The name of a drawing in web/src/pictures/drawings.ts. Empty means the one of the category.
ALTER TABLE titles ADD COLUMN artwork text NOT NULL DEFAULT '';
-- People read showtimes in the time of the venue, wherever they are themselves.
ALTER TABLE venues ADD COLUMN time_zone text NOT NULL DEFAULT 'Asia/Kolkata';

-- +goose Down
ALTER TABLE venues DROP COLUMN time_zone;
ALTER TABLE titles DROP COLUMN artwork;
