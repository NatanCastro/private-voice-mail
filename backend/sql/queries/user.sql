-- Returns no rows if the email is taken.
-- name: InsertUser :one
INSERT INTO users (id, email, password_hash)
VALUES ($1, $2, $3)
ON CONFLICT (email) DO NOTHING
RETURNING id;

-- name: GetUserByEmail :one
SELECT *
FROM users
WHERE email = $1;

-- Makes the changes that depend on the user's other rows wait for each other.
-- name: LockUser :one
SELECT id
FROM users
WHERE id = $1
FOR UPDATE;

-- name: UpdatePassword :one
UPDATE users
SET password_hash = $2
WHERE email = $1
RETURNING id;

-- Creates no session if the password changed after it was checked.
-- name: InsertSession :execrows
INSERT INTO sessions (token_hash, user_id, expires_at)
SELECT sqlc.arg(token_hash)::bytea, id, sqlc.arg(expires_at)::timestamptz
FROM users
WHERE id = sqlc.arg(user_id) AND password_hash = sqlc.arg(password_hash)
FOR SHARE;

-- name: GetSessionUser :one
SELECT users.id, users.email
FROM sessions
JOIN users ON users.id = sessions.user_id
WHERE sessions.token_hash = $1 AND sessions.expires_at > now();

-- name: DeleteSession :exec
DELETE FROM sessions
WHERE token_hash = $1;

-- name: DeleteUserSessions :exec
DELETE FROM sessions
WHERE user_id = $1;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions
WHERE expires_at <= now();
