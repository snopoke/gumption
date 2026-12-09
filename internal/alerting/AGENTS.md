# alerting

## Purpose
Owns: Rule evaluation, alert state machine, dispatch with cooldown (docs/design.md → Modules and boundaries).

Status: skeleton (m0-003). Only `port.go` exists; the feature that first needs
this module adds its types and implementation.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/alerting`: the alert evaluator the `worker` role runs and the rule service the `api` uses.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/alerting/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- Dispatch respects each rule's cooldown (design → Modules and boundaries).

No implementation exists yet, so no test proves these yet: the feature that
implements one adds its test and names it here.

## Allowed imports
Design cell: `platform`, `domain`, `query`, `metastore` port, `notify` port.

Enforced by `.go-arch-lint.yml` (components `alerting` and `alerting-impl`):
- `internal/alerting` (the port) may import: `internal/platform`, `internal/domain`, `internal/query`, `internal/metastore`, `internal/notify`; and itself, from an external test package (`alerting_test`).
- `internal/alerting/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: allowed in the port and in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/alerting/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 90%

## Gotchas
- None yet. Add to this list when something surprises you.
