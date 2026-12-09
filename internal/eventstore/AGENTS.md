# eventstore

## Purpose
Owns: `EventStore` port + ClickHouse adapter: inserts, run stitching, rollups, retention (docs/design.md → Modules and boundaries).

Status: skeleton (m0-003). Only `port.go` exists; the feature that first needs
this module adds its types and implementation.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/eventstore`: the `EventStore` interface; the ClickHouse adapter lives in a subpackage.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/eventstore/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- Duplicate events collapse on `event_id` (design → merge rules).

No implementation exists yet, so no test proves these yet: the feature that
implements one adds its test and names it here.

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
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 70%

## Gotchas
- None yet. Add to this list when something surprises you.
