-- name: ClaimIdempotencyKey :execrows
-- No row means the key was used before. If the first request is still running,
-- this waits until it has committed or rolled back.
INSERT INTO idempotency_keys (user_id, key, endpoint, request_hash)
VALUES (@user_id, @key, @endpoint, @request_hash)
ON CONFLICT (user_id, key) DO NOTHING;

-- name: IdempotentResponse :one
SELECT endpoint, request_hash, response_body
FROM idempotency_keys
WHERE user_id = @user_id AND key = @key;

-- name: StoreIdempotentResponse :exec
UPDATE idempotency_keys
SET response_status = @response_status, response_body = @response_body
WHERE user_id = @user_id AND key = @key;

-- name: DeleteOldIdempotencyKeys :execrows
DELETE FROM idempotency_keys WHERE created_at < now() - interval '24 hours';
