# api

## Purpose
Owns: Handlers generated from OpenAPI; thin mapping to services (docs/design.md → Modules and boundaries).

Status: skeleton (m0-003). Only `port.go` exists; the feature that first needs
this module adds its types and implementation.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/api`: the HTTP handler that `cmd/gumption` mounts; handlers are generated from `api/openapi.yaml` (human-owned) and map to service ports.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/api/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- Generated handlers are never hand-edited; CI regenerates them and fails on a diff.
- Handlers call service ports only, never adapters (`.go-arch-lint.yml`).

No implementation exists yet, so no test proves these yet: the feature that
implements one adds its test and names it here.

## Allowed imports
Design cell: service ports only, never adapters.

Enforced by `.go-arch-lint.yml` (components `api` and `api-impl`):
- `internal/api` (the port) may import: `internal/platform`, `internal/domain`, `internal/ingest`, `internal/query`, `internal/identity`, `internal/alerting`, `internal/notify`, `internal/probes`; and itself, from an external test package (`api_test`).
- `internal/api/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: allowed in the port and in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/api/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 70%

## Gotchas
- None yet. Add to this list when something surprises you.
