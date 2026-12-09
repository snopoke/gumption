# metastore

## Purpose
Owns: PostgreSQL via sqlc: projects, users, rules, dashboards, error-group status (docs/design.md → Modules and boundaries).

Status: adapter started (m0-008). `port.go` has no interfaces yet.
`postgres/` has `Open`, the migration runner `Migrate` (advisory lock), and the
sqlc-generated queries in `postgres/sqlcgen` (one query so far,
`ServerVersionNum`). `postgres/pgtest` (build tag `integration`) starts a
PostgreSQL testcontainer. Developer guide: `docs/dev/databases.md`.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/metastore`: the store interfaces for projects, users, rules, dashboards and error-group status; the sqlc-backed PostgreSQL adapter lives in a subpackage.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/metastore/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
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
- `Migrate` uses two pool connections (the lock's session and goose's), so it
  refuses a pool with `MaxConns` < 2. Tests that run two migrators give each
  its own pool: on a shared pool of 4 they starved the test's own queries.
- pgx's `stdlib.OpenDBFromPool` wraps the pool for goose; closing the wrapper
  does not close the pool.
- In sqlc query files, a comment above `-- name:` becomes the generated
  function's doc comment; put comments after the `-- name:` line.
