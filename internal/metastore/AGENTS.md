# metastore

## Purpose
Owns: PostgreSQL via sqlc: projects, users, rules, dashboards, error-group status (docs/design.md → Modules and boundaries).

Status: projects and ingest keys (m1-002), users and sessions (m1-008).
`port.go` has `ProjectStore`, `IngestKeyStore`, `UserStore` and
`SessionStore`, their types, the errors `ErrNotFound`, `ErrConflict`,
`ErrInvalid`, and the slug and name rules. `postgres/` has `Open`, the
migration runner `Migrate` (advisory lock), `Store` (both stores; `NewStore`,
`WithClock`, and `WithRandom` for tests) and the sqlc-generated queries in `postgres/sqlcgen`. Tables:
`projects`, `ingest_keys` (`schema/postgres/00002_projects_ingest_keys.sql`),
`users`, `sessions` (`schema/postgres/00003_users_sessions.sql`). `postgres/pgtest` (build tag `integration`) starts a
PostgreSQL testcontainer. Developer guide: `docs/dev/databases.md`.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/metastore`: the store interfaces for projects, users, rules, dashboards and error-group status; the sqlc-backed PostgreSQL adapter lives in a subpackage.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/metastore/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- Ingest key secrets are never stored or logged: only SHA-256 (`key_hash`)
  and a 12-character `hint`. A secret is `gik_` + 43 base64url characters
  (256 random bits); `AuthenticateIngestKey` rejects any other shape without
  a query. `TestIngestKeyStoredHashed`.
- A key authenticates while `revoked_at` is NULL and `expires_at` is NULL or
  later than the store's clock. Rotation sets the old key's `expires_at` to
  now + overlap (0 to `MaxRotationOverlap`, 30 days) and creates the new key
  in the same transaction, with the old row locked (`FOR UPDATE`). A key is
  rotated once: a revoked, expired or already rotated key gives
  `ErrConflict`, so a repeated request never leaves a second live successor.
  `TestIngestKeyRotationOverlap`, `TestIngestKeyRotationEdges`,
  `TestRotationLocksTheKeyRow` (fails without `FOR UPDATE`).
- `CreateFirstUser` creates an instance admin only on an empty `users`
  table, inside a transaction that holds `LOCK TABLE users IN SHARE ROW
  EXCLUSIVE MODE`: of concurrent calls exactly one succeeds, the rest get
  `ErrConflict` (`TestConcurrentFirstUsers`; it fails 3/3 without the lock).
- Users store only an argon2id PHC hash (CHECK `password_hash LIKE
  '$argon2id$%'`); emails are stored lowercased and trimmed (CHECK), unique.
  Hashing and email normalisation belong to the identity module.
- Sessions store only the SHA-256 of their token (`TestSessionStoredHashed`).
  A session is active while `expires_at` is later than the store's clock;
  `CreateSession` deletes the user's expired sessions; deleting a user
  deletes their sessions (`TestSessions`, `TestDeletingAUserDeletesTheirSessions`).
- Names are valid UTF-8 without NUL (PostgreSQL text rejects U+0000);
  SQLSTATE 22021 and CHECK violations map to `ErrInvalid`.
- A slug is a DNS label (1-63 of `a-z0-9-`) and never has the shape of a
  UUID, since API paths take a project's ID or slug. `ValidateSlug` and the
  migration's CHECK enforce the same rule (`TestProjectConstraintsInSchema`).
- Every time the store writes or compares comes from its clock (`WithClock`),
  truncated to microseconds (PostgreSQL's precision), in UTC. IDs are UUIDv7
  from PostgreSQL's `uuidv7()`, so the minimum server is PostgreSQL 18
  (`TestMigrateRoundTrip`, `docs/dev/databases.md`).
- Rotate and revoke are scoped to a project (`WHERE id AND project_id`): a key
  of another project is `ErrNotFound`. API handlers pass the `{project}` of
  the path. `TestIngestKeyCrossProject`.
- sqlc output is generated, never hand-edited (`just gen-check`); migrations under `schema/` are human-owned.
- Migrations run behind the advisory lock `postgres.MigrationLockKey`, held for
  the PostgreSQL migrations and every step passed to `Migrate` (cmd passes the
  ClickHouse migrations). Two migrators never apply a migration twice:
  `TestMigrateConcurrentMigrators` (its control,
  `TestConcurrentMigratorsWithoutLockConflict`, shows goose alone collides),
  `TestMigrateWaitsForLock`, `TestMigrateStepsRunUnderLock`,
  `TestMigrateCancelWhileWaiting`.
- Migrations are forward-only: `Migrate` only runs Up sections.
- `postgres` never imports package `schema`: cmd passes the migrations as an
  `fs.FS` (ADR 0003); tests read `schema/postgres` with `os.DirFS`.

## Allowed imports
Design cell: `platform`, `domain`.

Enforced by `.go-arch-lint.yml` (components `metastore` and `metastore-impl`):
- `internal/metastore` (the port) may import: `internal/platform`, `internal/domain`; and itself, from an external test package (`metastore_test`).
- `internal/metastore/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: allowed in the port and in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/metastore/...`
- Integration (Docker): `just test-integration`, or
  `go test -tags integration -count=1 ./internal/metastore/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 70%

## Gotchas
- sqlc maps `uuid` to `github.com/google/uuid.UUID` and `timestamptz` to
  `time.Time` (`*time.Time` when nullable) through overrides in `sqlc.yaml`.
  Select whole rows (`SELECT *`, `RETURNING *`) so a query returns the table's
  model type instead of a per-query row struct.
- `platform` has no Clock yet; the store takes `WithClock` (default
  `time.Now`). Pass the platform Clock once it exists.
- `Migrate` uses two pool connections (the lock's session and goose's), so it
  refuses a pool with `MaxConns` < 2. Tests that run two migrators give each
  its own pool: on a shared pool of 4 they starved the test's own queries.
- pgx's `stdlib.OpenDBFromPool` wraps the pool for goose; closing the wrapper
  does not close the pool.
- In sqlc query files, a comment above `-- name:` becomes the generated
  function's doc comment; put comments after the `-- name:` line.
