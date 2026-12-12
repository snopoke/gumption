-- Users and browser sessions (docs/design.md -> PostgreSQL, Access model;
-- feature m1-008). Forward-only: Down migrations are never run, so none is
-- written.
--
-- email is stored trimmed and lowercased, so the unique constraint makes
-- addresses that differ only in case one account. password_hash is an
-- argon2id hash in PHC string form ($argon2id$v=19$m=...,t=...,p=...$salt$hash);
-- the password itself is never stored. The first user to sign up becomes
-- instance admin (instance_admin); the store creates that user in a
-- transaction that locks the table, so two concurrent sign-ups cannot both
-- become the first user.
--
-- A session is stored only as the SHA-256 of its token (token_hash): the
-- token is 256 random bits, sent in an HTTP-only cookie, so a fast hash is
-- enough. A session authenticates until expires_at; logging out deletes the
-- row, and deleting a user deletes their sessions.

-- +goose Up
CREATE TABLE users (
    id             uuid        PRIMARY KEY DEFAULT uuidv7(),
    email          text        NOT NULL,
    name           text        NOT NULL,
    password_hash  text        NOT NULL,
    instance_admin boolean     NOT NULL DEFAULT false,
    created_at     timestamptz NOT NULL,
    CONSTRAINT users_email_key UNIQUE (email),
    CONSTRAINT users_email_format CHECK (
        email = lower(btrim(email))
        AND char_length(email) BETWEEN 3 AND 254
        AND email ~ '^[^@[:space:]]+@[^@[:space:]]+$'
    ),
    CONSTRAINT users_name_length CHECK (char_length(name) BETWEEN 1 AND 200),
    CONSTRAINT users_password_hash_format CHECK (password_hash LIKE '$argon2id$%')
);

CREATE TABLE sessions (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash bytea       NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    CONSTRAINT sessions_token_hash_key UNIQUE (token_hash),
    CONSTRAINT sessions_token_hash_length CHECK (octet_length(token_hash) = 32),
    CONSTRAINT sessions_expiry CHECK (expires_at > created_at)
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id, expires_at);
