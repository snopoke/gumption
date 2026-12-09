# metastore

## Purpose
Owns: PostgreSQL via sqlc: projects, users, rules, dashboards, error-group status (docs/design.md → Modules and boundaries).

Status: skeleton (m0-003). Only `port.go` exists; the feature that first needs
this module adds its types and implementation.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/metastore`: the store interfaces for projects, users, rules, dashboards and error-group status; the sqlc-backed PostgreSQL adapter lives in a subpackage.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/metastore/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- sqlc output is generated, never hand-edited; migrations under `schema/` are human-owned.

No implementation exists yet, so no test proves these yet: the feature that
implements one adds its test and names it here.

## Allowed imports
Design cell: `platform`, `domain`.

Enforced by `.go-arch-lint.yml` (components `metastore` and `metastore-impl`):
- `internal/metastore` (the port) may import: `internal/platform`, `internal/domain`; and itself, from an external test package (`metastore_test`).
- `internal/metastore/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: allowed in the port and in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/metastore/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 70%

## Gotchas
- None yet. Add to this list when something surprises you.
