-- One ticket for each seat of a paid booking, and pictures in emails for the
-- QR codes. docs/adr/0017 explains the tickets.

-- +goose Up
CREATE TABLE tickets (
    -- The first 48 bits of a random UUID are all random. With so few, the code on
    -- the ticket is short enough to type.
    id         bigint PRIMARY KEY DEFAULT ('x' || left(replace(gen_random_uuid()::text, '-', ''), 12))::bit(48)::bigint
               CHECK (id BETWEEN 0 AND 281474976710655),
    booking_id uuid NOT NULL REFERENCES bookings (id),
    seat_id    bigint NOT NULL REFERENCES seats (id),
    used_at    timestamptz, -- when it was scanned at the gate, NULL means not yet
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (booking_id, seat_id)
);
INSERT INTO tickets (booking_id, seat_id)
SELECT b.id, bs.seat_id FROM bookings b JOIN booking_seats bs ON bs.booking_id = b.id
WHERE b.status = 'confirmed';

CREATE INDEX bookings_user_idx ON bookings (user_id);

-- A list of {"name": ..., "png": ...}, with the picture in base64.
ALTER TABLE emails ADD COLUMN images jsonb NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE emails DROP COLUMN images;
DROP INDEX bookings_user_idx;
DROP TABLE tickets;
