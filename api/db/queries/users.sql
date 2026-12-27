-- name: SignInUser :one
-- The update changes nothing. It is there because DO NOTHING would not return
-- the row of a user who already exists.
INSERT INTO users (email) VALUES (@email)
ON CONFLICT (lower(email)) DO UPDATE SET email = users.email
RETURNING id, email;

-- name: UserByID :one
SELECT id, email FROM users WHERE id = @id;
