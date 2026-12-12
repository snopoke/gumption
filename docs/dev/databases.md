# Databases in development and tests

Gumption has two stateful dependencies (docs/design.md → Data storage):
PostgreSQL for metadata (module `metastore`) and ClickHouse for events
(module `eventstore`). This page covers running them locally, migrations,
generated queries, and integration tests.

## Running them: `compose.yaml`

```bash
just db-up          # docker compose up -d --wait: PostgreSQL 18 and ClickHouse 25.8
just migrate        # go run ./cmd/gumption migrate
just db-down        # stop them; `just db-down -v` also deletes the data
```

| Service | Ports (bound to 127.0.0.1) | Database | User / password |
| --- | --- | --- | --- |
| `postgres` | 5432 | `gumption` | `gumption` / `gumption` |
| `clickhouse` | 9000 (native), 8123 (HTTP) | `gumption` | `gumption` / `gumption` |

The credentials are for local development only.

ClickHouse runs with a low-memory configuration from `deploy/clickhouse/`:
`low-memory.xml` (server: memory capped at half the container's RAM, small
caches, 4 background threads, no system log tables) and
`low-memory-users.xml` (queries: `max_threads` 2, at most 1 GiB per query).
The compose service is limited to 1 GB and idles at about 80 MiB. The
integration tests mount the same two files, so a setting the server rejects
fails `just test-integration` (`TestServerUsesLowMemoryConfig`).

## Migrations: `schema/` and `gumption migrate`

- PostgreSQL migrations are in `schema/postgres/`, ClickHouse migrations in
  `schema/clickhouse/`. Both are [goose](https://github.com/pressly/goose) SQL
  files named `NNNNN_description.sql` (5-digit version), with a
  `-- +goose Up` section. Migrations are forward-only: write no Down section.
- `schema/` is human-owned (`.github/CODEOWNERS`): a PR that adds a
  migration needs the owner's approval.
- `schema/embed.go` embeds both directories in the binary. Only
  `cmd/gumption` imports package `schema`; it hands each store module its
  migrations as an `fs.FS` (ADR 0003).
- `gumption migrate [--config PATH] [--postgres DSN] [--clickhouse DSN]`
  applies every pending migration, PostgreSQL first, then ClickHouse. The
  DSNs are the configuration keys `postgres.dsn` and `clickhouse.dsn`
  ([configuration reference](../configuration.md)): a flag, else
  `$GUMPTION_POSTGRES_DSN` / `$GUMPTION_CLICKHOUSE_DSN`, else the
  configuration file, else the compose databases above. A second run prints
  `migrations: up to date (postgres 0 applied, clickhouse 0 applied)`.
- Each store records applied versions in goose's `goose_db_version` table.

### The migration lock

`gumption migrate` holds a PostgreSQL session-level advisory lock
(`postgres.MigrationLockKey`) for the whole run, both stores included. A
second migrator (another `gumption migrate`, or a replica starting at the
same time) waits for the lock, then finds nothing left to apply. ClickHouse
has no equivalent lock, so its migrations run inside the PostgreSQL one. If
a migrator dies, its session ends and PostgreSQL frees the lock.

Applying migrations at `gumption serve` startup (docs/design.md → Upgrades)
comes with the feature that first gives `serve` a database.

## PostgreSQL tables

Gumption needs **PostgreSQL 18 or later**: IDs default to `uuidv7()`, which
PostgreSQL added in 18 (`TestMigrateRoundTrip` checks the server version).

| Table | Migration | Holds |
| --- | --- | --- |
| `projects` | `00002_projects_ingest_keys.sql` | ID (UUIDv7), slug (a DNS label, never UUID-shaped), name |
| `ingest_keys` | `00002_projects_ingest_keys.sql` | per-project ingest keys: SHA-256 of the secret, a 12-character hint, `expires_at` (set by rotation), `revoked_at` |
| `users` | `00003_users_sessions.sql` | ID (UUIDv7), email (trimmed, lowercased, unique), name, argon2id PHC `password_hash`, `instance_admin` (the first user) |
| `sessions` | `00003_users_sessions.sql` | browser sessions: SHA-256 of the cookie token, `expires_at`; deleted with their user |

The Go side is `internal/metastore` (ports `ProjectStore`, `IngestKeyStore`)
and `internal/metastore/postgres.Store`; its `AGENTS.md` lists the rules
(hashing, rotation overlap, slugs).

## Generated queries: sqlc

Hand-written PostgreSQL queries live in
`internal/metastore/postgres/queries/*.sql`. `just gen` runs `sqlc generate`
(config: `sqlc.yaml`, schema: `schema/postgres`) and writes typed Go into
`internal/metastore/postgres/sqlcgen/` (pgx v5). Never edit that directory:
`just gen-check` (part of `just check`) regenerates on a temporary copy and
fails if the committed code differs. sqlc is pinned in `mise.toml`.

## Integration tests: testcontainers

```bash
just test-integration   # go test -tags integration -count=1 -coverpkg=./... ./...
```

Files with the build tag `integration` start real servers in Docker with
[testcontainers](https://golang.testcontainers.org), using the images that
`compose.yaml` names (so tests and development run the same versions):

- `internal/metastore/postgres/pgtest`: `Start` a PostgreSQL container;
  `NewDatabase(t)` gives each test an empty database of its own.
- `internal/eventstore/clickhouse/chtest`: `Start` a ClickHouse container
  with the `deploy/clickhouse` configuration.

Each package starts its containers once, in `TestMain`. `just test` and
`just check` do not need Docker; `just test-integration` does (CI runs it in
the `integration` job, then the coverage gate: docs/dev/ci.md). `just lint` and `just arch` check the tagged files too.
