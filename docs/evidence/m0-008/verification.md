# m0-008 verification (2026-12-09, sk/awesome-euler-8y3ob9)

Docker 29.9.3, Compose v5.7.1, in the agent sandbox.

1. `just db-down -v && just db-up`: both services healthy. `docker stats`:
   postgres 36 MiB, clickhouse 93 MiB of its 1 GiB limit. In ClickHouse,
   `system.server_settings` shows `max_server_memory_usage_to_ram_ratio` 0.5,
   `mark_cache_size` 268435456, `background_pool_size` 4; no `system.*_log`
   tables; `getSetting('max_threads')` = 2.
2. `go run ./cmd/gumption migrate` on the fresh databases:
   `postgres: applied 00001_init.sql`, `clickhouse: applied 00001_init.sql`;
   second run: `migrations: up to date (postgres 0 applied, clickhouse 0 applied)`.
   `goose_db_version` holds versions 0 and 1 in both stores.
   Two `gumption migrate` processes started together on fresh databases: one
   applied both migrations, the other printed "0 applied"; version 1 has one row.
3. `just gen` runs `sqlc generate`; `just gen-check` covers
   `internal/metastore/postgres/sqlcgen`. Mutations: appending a line to
   `sqlcgen/db.go`, and changing `queries/server.sql` without regenerating,
   each fail `just gen-check` with `stale: ...`.
4. `just test-integration`: ok for `cmd/gumption` (TestMigrateCommand),
   `internal/metastore/postgres` (TestMigrateRoundTrip and the lock tests),
   `internal/eventstore/clickhouse` (TestMigrateRoundTrip,
   TestMigrateAppliesNewMigrations, TestServerUsesLowMemoryConfig).
5. Lock tests: TestMigrateConcurrentMigrators, its control
   TestConcurrentMigratorsWithoutLockConflict (goose without the lock: the
   second migrator fails), TestMigrateWaitsForLock,
   TestMigrateStepsRunUnderLock, TestMigrateCancelWhileWaiting; three runs in
   a row (`-count=3`) pass. Mutation: replacing the lock with a no-op fails
   four of them.
6. `just check` exit 0; `just lint` and `just arch` include the 7 files behind
   the `integration` tag; `just arch-canaries`: 2113 forbidden imports caught
   (schema package added to the matrix).
