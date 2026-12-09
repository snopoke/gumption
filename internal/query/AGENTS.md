# query

## Purpose
Owns: Turns `MetricQuery` and `RunListQuery` into store reads; picks raw, 1-minute or 1-hour tier (docs/design.md → Modules and boundaries).

Status: skeleton (m0-003). Only `port.go` exists; the feature that first needs
this module adds its types and implementation.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/query`: the query service that runs a `MetricQuery` or `RunListQuery` against the `EventStore` port.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/query/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- Every generated ClickHouse query has a golden-file test.

No implementation exists yet, so no test proves these yet: the feature that
implements one adds its test and names it here.

## Allowed imports
Design cell: `platform`, `domain`, `eventstore` port.

Enforced by `.go-arch-lint.yml` (components `query` and `query-impl`):
- `internal/query` (the port) may import: `internal/platform`, `internal/domain`, `internal/eventstore`; and itself, from an external test package (`query_test`).
- `internal/query/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: allowed in the port and in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/query/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 90%

## Gotchas
- None yet. Add to this list when something surprises you.
