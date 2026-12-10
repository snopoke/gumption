# platform

## Purpose
Owns: Config, logging, self-metrics, clock, ID generation (docs/design.md → Modules and boundaries).

Status: skeleton (m0-003). Only `port.go` exists; the feature that first needs
this module adds its types and implementation.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/platform`: configuration loading, the structured logger, self-metrics, the Clock and ID generators (UUIDv7), and the supervised goroutine helpers every other module uses instead of a bare `go` statement.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/platform/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Contracts
The configuration struct (m1-001) goes in `config.go` or `config_*.go` of
this package, or under `internal/platform/config/`. Those are the paths the
docs-drift check (`scripts/docs_drift.py`) pairs with `docs/configuration.md`:
a change to them needs a change to that page in the same PR. Putting the
struct elsewhere means adding a rule there first.

## Invariants
- Imports only the Go standard library (no third-party module, no other internal module). Enforced by `.go-arch-lint.yml`.
- The only package allowed to contain `go` statements (`.golangci.yml` ruleguard exemption); every goroutine it starts is owned, recovers panics, and stops on shutdown.

No implementation exists yet, so no test proves these yet: the feature that
implements one adds its test and names it here.

## Allowed imports
Design cell: Go standard library only.

Enforced by `.go-arch-lint.yml` (components `platform` and `platform-impl`):
- `internal/platform` (the port) may import nothing but itself, from an external test package (`platform_test`).
- `internal/platform/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: none, in the port or in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/platform/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 70%

## Gotchas
- The import cell says "stdlib only": a third-party library here needs an ADR and a change to `.go-arch-lint.yml` (human-owned).
