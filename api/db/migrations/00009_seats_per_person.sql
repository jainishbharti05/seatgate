-- How many seats of one event a person can have in total. docs/adr/0019
-- explains how that is enforced.

-- +goose Up
ALTER TABLE events
    ADD COLUMN max_seats_per_user integer NOT NULL DEFAULT 10,
    ADD CONSTRAINT events_max_seats_per_user_check CHECK (max_seats_per_user >= max_seats_per_hold);

-- +goose Down
ALTER TABLE events DROP COLUMN max_seats_per_user;
