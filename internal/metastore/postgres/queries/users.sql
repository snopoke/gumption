-- name: LockUsers :exec
-- Serialises first-user sign-ups: held until the transaction ends. Reads of
-- users (login, sessions) are not blocked.
LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE;

-- name: AnyUser :one
SELECT EXISTS (SELECT 1 FROM users) AS any_user;

-- name: CreateUser :one
INSERT INTO users (email, name, password_hash, instance_admin, created_at)
VALUES (@email, @name, @password_hash, @instance_admin, @created_at)
RETURNING *;

-- name: UserByEmail :one
SELECT * FROM users WHERE email = @email;

-- name: UserByID :one
SELECT * FROM users WHERE id = @id;
