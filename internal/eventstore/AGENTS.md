# eventstore

## Purpose
Owns: `EventStore` port + ClickHouse adapter: inserts, run stitching, rollups, retention (docs/design.md → Modules and boundaries).

Status: adapter started (m0-008). `port.go` has `EventWriter` and
`ReceivedEvent` (m1-003), which ingest writes accepted events to; no adapter
implements `EventWriter` yet (m1-004 adds the ClickHouse one).
`clickhouse/` has `Open` and the migration runner `Migrate` (goose, ClickHouse
dialect). `clickhouse/chtest` (build tag `integration`) starts a ClickHouse
testcontainer with the low-memory configuration of `deploy/clickhouse`.
Developer guide: `docs/dev/databases.md`.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/eventstore`: `EventWriter` (`WriteEvents(ctx, []ReceivedEvent)`), and later the read side; the ClickHouse adapter lives in a subpackage.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/eventstore/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- Duplicate events collapse on `event_id` (design → merge rules). No test yet:
  the feature that writes events adds it and names it here.
- ClickHouse migrations take no lock of their own: run `clickhouse.Migrate`
  inside the PostgreSQL migration lock (`postgres.Migrate` steps), as
  `gumption migrate` does. Applying is idempotent:
  `TestMigrateRoundTrip`, `TestMigrateAppliesNewMigrations`.
- `clickhouse` never imports package `schema`: cmd passes the migrations as an
  `fs.FS` (ADR 0003); tests read `schema/clickhouse` with `os.DirFS`.
- The dev and test servers load `deploy/clickhouse`: `TestServerUsesLowMemoryConfig`.

## Allowed imports
Design cell: `platform`, `domain`.

Enforced by `.go-arch-lint.yml` (components `eventstore` and `eventstore-impl`):
- `internal/eventstore` (the port) may import: `internal/platform`, `internal/domain`; and itself, from an external test package (`eventstore_test`).
- `internal/eventstore/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: allowed in the port and in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/eventstore/...`
- Integration (Docker): `just test-integration`, or
  `go test -tags integration -count=1 ./internal/eventstore/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 70%

## Gotchas
- A low-memory `background_pool_size` must keep
  `background_pool_size × background_merges_mutations_concurrency_ratio` at or
  above the `merge_tree` `number_of_free_entries_in_pool_*` settings, or the
  server refuses to start (`deploy/clickhouse/low-memory.xml`).
- The compose file sets no `nofile` ulimit: some sandboxes cannot raise it,
  and ClickHouse only warns without it.
- Plugins for this port (`plugins/<port>/<name>/`) declare their configuration struct in `config.go` or `config_*.go` of their package. The docs-drift check (`scripts/docs_drift.py`, docs/dev/ci.md -> Contract checks) pairs only those files with `docs/plugins/<port>/<name>.md`; a struct elsewhere escapes it.
