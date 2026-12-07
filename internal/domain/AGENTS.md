# domain

## Purpose
Owns: Event, run, and query types; merge rules; validation. Pure code, no I/O (docs/design.md → Modules and boundaries).

Status: skeleton (m0-003). Only `port.go` exists; the feature that first needs
this module adds its types and implementation.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/domain`: the event, run and query types shared by every module, the merge rules that fold events into runs, and validation.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/domain/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- Pure code: no I/O, no third-party modules. Enforced by `.go-arch-lint.yml` (no vendor imports).
- Merge rules stay commutative and idempotent (property tests arrive with the merge rules).

No implementation exists yet, so no test proves these yet: the feature that
implements one adds its test and names it here.

## Allowed imports
Design cell: `platform`.

Enforced by `.go-arch-lint.yml` (components `domain` and `domain-impl`):
- `internal/domain` (the port) may import: `internal/platform`; and itself, from an external test package (`domain_test`).
- `internal/domain/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: none, in the port or in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/domain/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 90%

## Gotchas
- `internal/domain/query*.go` (MetricQuery definitions) is a human-owned contract (`.github/CODEOWNERS`).
