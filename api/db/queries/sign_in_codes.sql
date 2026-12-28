-- name: LockSignInEmail :exec
-- Until the transaction ends, nobody else can ask for a code for this email.
-- Otherwise requests at the same moment would not see each other's codes.
SELECT pg_advisory_xact_lock(hashtextextended('sign-in ' || @email::text, 0));

-- name: SignInCodeEmail :one
SELECT email FROM sign_in_codes WHERE id = @id;

-- name: RecentSignInCodes :one
-- How many codes went to this email within the last hour, and in how many
-- seconds the oldest of them is an hour old. now() is when this transaction began.
-- If it then waited for the lock, a code can be newer than that, so without the
-- limit the answer would be a little more than an hour.
SELECT count(*) AS sent,
       least(coalesce(extract(epoch FROM min(created_at) + interval '1 hour' - now()), 0), 3600)::float8 AS oldest_ends_in
FROM sign_in_codes
WHERE email = @email AND created_at > now() - interval '1 hour';

-- name: InsertSignInCode :execrows
INSERT INTO sign_in_codes (id, email, code_hash, expires_at)
VALUES (@id, @email, @code_hash, now() + make_interval(secs => @valid_seconds))
ON CONFLICT (id) DO NOTHING;

-- name: TrySignInCode :one
-- Counts the attempt and compares in one statement, so guesses at the same
-- moment wait for each other. No row means that the code can't be used any more.
UPDATE sign_in_codes
SET attempts = attempts + 1,
    used_at = CASE WHEN code_hash = @code_hash THEN now() END
WHERE id = @id AND used_at IS NULL AND attempts < @max_attempts AND expires_at > now()
RETURNING email, attempts, (used_at IS NOT NULL)::boolean AS correct;

-- name: DeleteOldSignInCodes :execrows
-- They are kept for longer than they work, because RecentSignInCodes counts them.
DELETE FROM sign_in_codes WHERE created_at < now() - interval '2 hours';
