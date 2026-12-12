-- name: CreateSession :one
INSERT INTO sessions (user_id, token_hash, created_at, expires_at)
VALUES (@user_id, @token_hash, @created_at, @expires_at)
RETURNING *;

-- name: ActiveSessionByHash :one
-- The session whose token hashes to token_hash, if it is active at `at`,
-- and its user.
SELECT sqlc.embed(sessions), sqlc.embed(users)
FROM sessions JOIN users ON users.id = sessions.user_id
WHERE sessions.token_hash = @token_hash AND sessions.expires_at > @at::timestamptz;

-- name: DeleteSessionByHash :execrows
DELETE FROM sessions WHERE token_hash = @token_hash;

-- name: DeleteExpiredSessions :execrows
-- Removes the user's sessions that stopped authenticating at or before `at`.
DELETE FROM sessions WHERE user_id = @user_id AND expires_at <= @at::timestamptz;
