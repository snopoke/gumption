-- name: CreateIngestKey :one
INSERT INTO ingest_keys (project_id, name, hint, key_hash, created_at)
VALUES (@project_id, @name, @hint, @key_hash, @created_at)
RETURNING *;

-- name: IngestKeyForUpdate :one
-- Locks the key's row, so two rotations of one key are serialised.
SELECT *
FROM ingest_keys WHERE id = @id AND project_id = @project_id FOR UPDATE;

-- name: ExpireIngestKey :exec
UPDATE ingest_keys SET expires_at = @expires_at WHERE id = @id;

-- name: RevokeIngestKey :execrows
-- Revoking twice keeps the first time.
UPDATE ingest_keys SET revoked_at = COALESCE(revoked_at, @revoked_at)
WHERE id = @id AND project_id = @project_id;

-- name: ListIngestKeys :many
SELECT *
FROM ingest_keys WHERE project_id = @project_id
ORDER BY created_at, id;

-- name: ActiveIngestKeyByHash :one
-- The key whose secret hashes to key_hash, if it authenticates at `at`.
SELECT *
FROM ingest_keys
WHERE key_hash = @key_hash
  AND revoked_at IS NULL
  AND (expires_at IS NULL OR expires_at > @at::timestamptz);
