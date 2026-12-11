-- Projects and their ingest keys (docs/design.md -> PostgreSQL; feature m1-002).
-- Forward-only: Down migrations are never run, so none is written.
--
-- A project is addressed by its UUID or its slug (`/api/v1/projects/{project}`
-- accepts either), so a slug may never have the shape of a UUID (hyphenated,
-- or the 32 hex digits Go's uuid.Parse also accepts).
--
-- An ingest key is stored only as the SHA-256 of its secret (key_hash); the
-- secret is shown once, when the key is created. Keys are 256-bit random
-- values, so a fast hash is enough: there is nothing to brute-force. `hint`
-- is the secret's first characters, for telling keys apart in the UI.
-- Rotation sets expires_at on the old key (the overlap window) and creates a
-- new one; a key authenticates while revoked_at is NULL and expires_at is
-- NULL or in the future.

-- +goose Up
CREATE TABLE projects (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    slug       text        NOT NULL,
    name       text        NOT NULL,
    created_at timestamptz NOT NULL,
    CONSTRAINT projects_slug_key UNIQUE (slug),
    CONSTRAINT projects_slug_format CHECK (
        slug ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'
        AND slug !~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
        AND slug !~ '^[0-9a-f]{32}$'
    ),
    CONSTRAINT projects_name_length CHECK (char_length(name) BETWEEN 1 AND 200)
);

CREATE TABLE ingest_keys (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    project_id uuid        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name       text        NOT NULL,
    hint       text        NOT NULL,
    key_hash   bytea       NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz,
    revoked_at timestamptz,
    CONSTRAINT ingest_keys_key_hash_key UNIQUE (key_hash),
    CONSTRAINT ingest_keys_key_hash_length CHECK (octet_length(key_hash) = 32),
    CONSTRAINT ingest_keys_name_length CHECK (char_length(name) <= 200)
);

CREATE INDEX ingest_keys_project_id_idx ON ingest_keys (project_id, created_at);
