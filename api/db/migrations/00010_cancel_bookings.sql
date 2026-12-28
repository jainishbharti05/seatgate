-- A seat can be sold again after its booking was canceled. docs/adr/0020
-- explains why this is safe.

-- +goose Up
ALTER TABLE bookings
    ADD COLUMN canceled_at timestamptz,
    DROP CONSTRAINT bookings_status_check,
    ADD CONSTRAINT bookings_status_check CHECK (status IN ('pending_capture', 'confirmed', 'capture_failed', 'canceled')),
    ADD CONSTRAINT bookings_canceled_at_check CHECK ((status = 'canceled') = (canceled_at IS NOT NULL));

-- Rule 2. A seat is in at most one booking at a time. The rows of canceled
-- bookings stay, with live = false.
ALTER TABLE booking_seats
    ADD COLUMN live boolean NOT NULL DEFAULT true,
    DROP CONSTRAINT booking_seats_pkey,
    ADD PRIMARY KEY (booking_id, seat_id);
CREATE UNIQUE INDEX booking_seats_one_live_per_seat ON booking_seats (seat_id) WHERE live;
DROP INDEX booking_seats_booking_idx; -- the new primary key does its work

-- +goose Down
-- The old schema has no canceled bookings. The nearest thing is one that could
-- not be paid: it has no seats either, and nobody gets in with it.
DELETE FROM booking_seats WHERE NOT live;
DROP INDEX booking_seats_one_live_per_seat;
CREATE INDEX booking_seats_booking_idx ON booking_seats (booking_id);
ALTER TABLE booking_seats
    DROP CONSTRAINT booking_seats_pkey,
    DROP COLUMN live,
    ADD PRIMARY KEY (seat_id);
ALTER TABLE bookings
    DROP CONSTRAINT bookings_canceled_at_check,
    DROP CONSTRAINT bookings_status_check;
UPDATE bookings SET status = 'capture_failed' WHERE status = 'canceled';
ALTER TABLE bookings
    DROP COLUMN canceled_at,
    ADD CONSTRAINT bookings_status_check CHECK (status IN ('pending_capture', 'confirmed', 'capture_failed'));
