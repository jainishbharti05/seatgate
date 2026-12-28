-- name: QueueEmail :exec
INSERT INTO emails (recipient, subject, body_text, body_html, images, expires_at)
VALUES (@recipient, @subject, @body_text, @body_html, @images, now() + make_interval(secs => @valid_seconds));

-- name: LeaseEmails :many
-- A worker that dies while it sends leaves the row, and after the 30 seconds
-- another one sends it.
UPDATE emails e
SET attempts = e.attempts + 1, next_attempt_at = now() + interval '30 seconds'
WHERE e.id IN (
    SELECT q.id FROM emails q
    WHERE q.next_attempt_at <= now() AND q.expires_at > now()
    ORDER BY q.next_attempt_at
    LIMIT @batch_size
    FOR UPDATE SKIP LOCKED
)
RETURNING e.id, e.recipient, e.subject, e.body_text, e.body_html, e.images, e.attempts;

-- name: DeleteSentEmail :exec
DELETE FROM emails WHERE id = @id;

-- name: RecordEmailFailure :exec
-- Tries again after 2, 4, 8 seconds and so on, up to 5 minutes.
UPDATE emails
SET last_error = @last_error, next_attempt_at = now() + make_interval(secs => least(power(2, attempts), 300))
WHERE id = @id;

-- name: DeleteExpiredEmails :execrows
DELETE FROM emails WHERE expires_at <= now();
