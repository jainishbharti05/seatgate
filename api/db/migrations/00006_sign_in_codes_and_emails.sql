-- One-time codes for signing in, and the emails that wait to be sent.

-- +goose Up
CREATE TABLE sign_in_codes (
    id         uuid PRIMARY KEY, -- chosen by the browser that asks, and only that browser knows it
    email      text NOT NULL,
    code_hash  bytea NOT NULL,
    attempts   integer NOT NULL DEFAULT 0,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sign_in_codes_email_idx ON sign_in_codes (email, created_at);
CREATE INDEX sign_in_codes_created_idx ON sign_in_codes (created_at);

-- A row is an email that has not been sent yet. Sending it deletes the row,
-- because the text can have a code in it.
CREATE TABLE emails (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    recipient       text NOT NULL,
    subject         text NOT NULL,
    body_text       text NOT NULL,
    body_html       text NOT NULL,
    expires_at      timestamptz NOT NULL, -- after this it is useless and gets deleted
    attempts        integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX emails_work_idx ON emails (next_attempt_at);

-- +goose Down
DROP TABLE emails;
DROP TABLE sign_in_codes;
