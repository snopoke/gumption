# identity

## Purpose
Owns: Users, sessions, invites, API tokens, project membership, authorisation checks (docs/design.md → Modules and boundaries).

Status: skeleton (m0-003). Only `port.go` exists; the feature that first needs
this module adds its types and implementation.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/identity`: authentication and the authorisation checks the `api` calls for every operation.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/identity/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- Every API operation declares a permission (design → Mechanical guardrails 8).

No implementation exists yet, so no test proves these yet: the feature that
implements one adds its test and names it here.

## Allowed imports
Design cell: `platform`, `domain`, `metastore` port.

Enforced by `.go-arch-lint.yml` (components `identity` and `identity-impl`):
- `internal/identity` (the port) may import: `internal/platform`, `internal/domain`, `internal/metastore`; and itself, from an external test package (`identity_test`).
- `internal/identity/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: allowed in the port and in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/identity/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 90%

## Gotchas
- This whole directory is human-owned (`.github/CODEOWNERS`): every PR that touches it needs the owner's approval.
