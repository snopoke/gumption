# ADR 0003: SQL migrations are embedded by package `schema`, imported only by `cmd`

- **Status:** accepted (snopoke, 2026-12-11, D-013: https://github.com/snopoke/gumption/issues/41#issuecomment-7626047584)
- **Date:** 2026-12-09
- **Proposed by:** sk/awesome-euler-8y3ob9 (m0-008)

## Context
docs/design.md → Repository layout puts the SQL migrations in `schema/`, and
→ Deployment says the binary runs them (`gumption migrate`, and at startup).
The binary must carry the files, so they are embedded with `go:embed`. A
`go:embed` pattern cannot name a parent directory, so the embedding package
must sit at or above `schema/`. The migrations belong to two modules:
`schema/postgres` to `metastore`, `schema/clickhouse` to `eventstore`
(docs/design.md → Modules and boundaries).

## Decision
`schema/embed.go` (package `schema`) embeds `postgres/*.sql` and
`clickhouse/*.sql` and exposes them as two `fs.FS` values. It imports only the
standard library. `.go-arch-lint.yml` gets a `schema` component (root package
only) that may import itself, and only `cmd` may import it. `cmd/gumption`
passes each store module its migrations as an `fs.FS`
(`postgres.Migrate(ctx, pool, schema.Postgres(), ...)`,
`clickhouse.Migrate(ctx, db, schema.ClickHouse())`), the same way it wires
every other implementation. `scripts/arch_canaries.py` checks the rule with
the same matrix it uses for `web`.

## Consequences
- The store modules keep the import cells of the design table: neither
  imports `schema`, and their tests read the same files with `os.DirFS`.
- A migration is a file under `schema/` (human-owned): no Go change is needed
  to add one.
- Another Go package under `schema/` needs its own component.

## Alternatives considered
1. Embed from `internal/metastore/postgres` and `internal/eventstore/clickhouse`
   by moving the SQL files there: breaks the layout in docs/design.md and the
   human ownership of `schema/` in CODEOWNERS.
2. Let `metastore` and `eventstore` import `schema`: adds an edge the design
   table does not list, for no gain over passing an `fs.FS`.
3. Copy the files next to the code in `just gen`: two copies to keep in step,
   and generated SQL the owner would review twice.
