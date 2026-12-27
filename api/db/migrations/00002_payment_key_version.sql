-- +goose Up
-- Stripe stores its answer to a request under our idempotency key, including a
-- 500. Trying again for real needs a new key, so the key ends in this number.
ALTER TABLE payments ADD COLUMN key_version integer NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE payments DROP COLUMN key_version;
