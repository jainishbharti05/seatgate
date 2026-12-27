-- The full schema from docs/DATA_MODEL.md, which explains every constraint.

-- +goose Up
CREATE TABLE users (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email      text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_key ON users (lower(email));

CREATE TABLE events (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name                text NOT NULL,
    venue               text NOT NULL,
    starts_at           timestamptz NOT NULL,
    lobby_opens_at      timestamptz NOT NULL,
    sale_starts_at      timestamptz NOT NULL,
    currency            text NOT NULL DEFAULT 'usd' CHECK (currency = 'usd'),
    admit_per_minute    integer NOT NULL CHECK (admit_per_minute BETWEEN 0 AND 100000),
    hold_seconds        integer NOT NULL DEFAULT 300 CHECK (hold_seconds > 0),
    payment_seconds     integer NOT NULL DEFAULT 600 CHECK (payment_seconds > 0),
    max_seats_per_hold  integer NOT NULL DEFAULT 6 CHECK (max_seats_per_hold BETWEEN 1 AND 10),
    created_at          timestamptz NOT NULL DEFAULT now(),
    CHECK (lobby_opens_at <= sale_starts_at AND sale_starts_at < starts_at)
);

CREATE TABLE sections (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id    uuid NOT NULL REFERENCES events (id),
    name        text NOT NULL,
    price_cents bigint NOT NULL CHECK (price_cents >= 50),
    position    integer NOT NULL,
    UNIQUE (event_id, name)
);

CREATE TABLE seats (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id    uuid NOT NULL REFERENCES events (id),
    section_id  bigint NOT NULL REFERENCES sections (id),
    row_label   text NOT NULL,
    seat_number integer NOT NULL CHECK (seat_number > 0),
    UNIQUE (section_id, row_label, seat_number)
);
CREATE INDEX seats_event_idx ON seats (event_id);

CREATE TABLE holds (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id    uuid NOT NULL REFERENCES events (id),
    user_id     uuid NOT NULL REFERENCES users (id),
    status      text NOT NULL DEFAULT 'active'
                CHECK (status IN ('active', 'paying', 'booked', 'released', 'expired')),
    total_cents bigint NOT NULL CHECK (total_cents > 0),
    expires_at  timestamptz NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    closed_at   timestamptz
);
-- Rule 3.
CREATE UNIQUE INDEX holds_one_open_per_user ON holds (event_id, user_id)
    WHERE status IN ('active', 'paying');
-- The sweeper reads only this index.
CREATE INDEX holds_expiry_idx ON holds (expires_at)
    WHERE status IN ('active', 'paying');

CREATE TABLE seat_claims (
    hold_id uuid NOT NULL REFERENCES holds (id),
    seat_id bigint NOT NULL REFERENCES seats (id),
    live    boolean NOT NULL DEFAULT true,
    PRIMARY KEY (hold_id, seat_id)
);
-- Rule 1. This is the index that prevents overselling.
CREATE UNIQUE INDEX seat_claims_one_live_per_seat ON seat_claims (seat_id) WHERE live;

CREATE TABLE payments (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    hold_id         uuid NOT NULL UNIQUE REFERENCES holds (id),
    provider_ref    text UNIQUE,
    amount_cents    bigint NOT NULL CHECK (amount_cents > 0),
    currency        text NOT NULL CHECK (currency = 'usd'),
    status          text NOT NULL DEFAULT 'creating' CHECK (status IN (
                        'creating', 'requires_payment', 'capture_pending', 'captured',
                        'cancel_pending', 'canceled', 'refund_pending', 'refunded', 'failed')),
    attempts        integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
-- The payment worker reads only unfinished rows.
CREATE INDEX payments_work_idx ON payments (next_attempt_at)
    WHERE status IN ('creating', 'requires_payment', 'capture_pending', 'cancel_pending', 'refund_pending');

CREATE TABLE bookings (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    hold_id     uuid NOT NULL UNIQUE REFERENCES holds (id),
    event_id    uuid NOT NULL REFERENCES events (id),
    user_id     uuid NOT NULL REFERENCES users (id),
    status      text NOT NULL DEFAULT 'pending_capture'
                CHECK (status IN ('pending_capture', 'confirmed', 'capture_failed')),
    total_cents bigint NOT NULL CHECK (total_cents > 0),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX bookings_event_idx ON bookings (event_id);

-- Rule 2. The primary key on seat_id is the constraint.
CREATE TABLE booking_seats (
    seat_id    bigint PRIMARY KEY REFERENCES seats (id),
    booking_id uuid NOT NULL REFERENCES bookings (id)
);
CREATE INDEX booking_seats_booking_idx ON booking_seats (booking_id);

CREATE TABLE idempotency_keys (
    user_id         uuid NOT NULL REFERENCES users (id),
    key             text NOT NULL CHECK (length(key) BETWEEN 8 AND 255),
    endpoint        text NOT NULL,
    request_hash    bytea NOT NULL,
    response_status integer,
    response_body   jsonb,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, key)
);
CREATE INDEX idempotency_keys_created_idx ON idempotency_keys (created_at);

CREATE TABLE webhook_events (
    event_id        text PRIMARY KEY,
    type            text NOT NULL,
    payload         jsonb NOT NULL,
    received_at     timestamptz NOT NULL DEFAULT now(),
    processed_at    timestamptz,
    attempts        integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error      text
);
CREATE INDEX webhook_events_work_idx ON webhook_events (next_attempt_at) WHERE processed_at IS NULL;

-- +goose Down
DROP TABLE webhook_events;
DROP TABLE idempotency_keys;
DROP TABLE booking_seats;
DROP TABLE bookings;
DROP TABLE payments;
DROP TABLE seat_claims;
DROP TABLE holds;
DROP TABLE seats;
DROP TABLE sections;
DROP TABLE events;
DROP TABLE users;
