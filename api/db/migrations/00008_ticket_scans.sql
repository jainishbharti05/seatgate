-- Which scan has used a ticket. docs/adr/0018 explains why the gate needs it.

-- +goose Up
ALTER TABLE tickets
    ADD COLUMN scan_id uuid, -- chosen by the scanner, so that it can ask again
    ADD CONSTRAINT tickets_used_by_a_scan CHECK ((used_at IS NULL) = (scan_id IS NULL));

-- +goose Down
ALTER TABLE tickets DROP CONSTRAINT tickets_used_by_a_scan, DROP COLUMN scan_id;
