# ingest

## Purpose
Owns: HTTP intake, ingest-key auth, decoding, validation, batching, write to `EventSink` (docs/design.md → Modules and boundaries).

Status: skeleton (m0-003). Only `port.go` exists; the feature that first needs
this module adds its types and implementation.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/ingest`: the `EventSink` that other modules (`probes`) write samples to, and the ingest service the `api` mounts.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/ingest/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- One bad event never fails a whole batch (design → Wire protocol).

No implementation exists yet, so no test proves these yet: the feature that
implements one adds its test and names it here.

## Allowed imports
Design cell: `domain`, `eventstore` port, `metastore` port.

Enforced by `.go-arch-lint.yml` (components `ingest` and `ingest-impl`):
- `internal/ingest` (the port) may import: `internal/domain`, `internal/eventstore`, `internal/metastore`; and itself, from an external test package (`ingest_test`).
- `internal/ingest/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: allowed in the port and in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/ingest/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 70%

## Gotchas
- None yet. Add to this list when something surprises you.
