-- name: InsertWebhookEvent :execrows
-- Stripe can send an event more than once. The second time adds no row.
INSERT INTO webhook_events (event_id, type, payload)
VALUES (@event_id, @type, @payload)
ON CONFLICT (event_id) DO NOTHING;

-- name: LeaseWebhookEvents :many
UPDATE webhook_events w
SET attempts = w.attempts + 1, next_attempt_at = now() + interval '30 seconds'
WHERE w.event_id IN (
    SELECT q.event_id FROM webhook_events q
    WHERE q.processed_at IS NULL AND q.next_attempt_at <= now()
    ORDER BY q.next_attempt_at
    LIMIT @batch_size
    FOR UPDATE SKIP LOCKED
)
RETURNING w.event_id, w.type, w.payload, w.attempts;

-- name: MarkWebhookProcessed :exec
UPDATE webhook_events SET processed_at = now(), last_error = NULL WHERE event_id = @event_id;

-- name: RecordWebhookFailure :exec
UPDATE webhook_events SET last_error = @last_error WHERE event_id = @event_id;

-- name: DeleteOldWebhookEvents :execrows
-- Stripe sends an event again for at most three days. After that the row only
-- helps to find out what happened. Events that were never processed stay.
DELETE FROM webhook_events WHERE processed_at < now() - interval '30 days';
