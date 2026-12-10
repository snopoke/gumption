# notify

## Purpose
Owns: `Notifier` port + built-in plugins (Slack, Instatus, webhook, email) (docs/design.md → Modules and boundaries).

Status: skeleton (m0-003). Only `port.go` exists; the feature that first needs
this module adds its types and implementation.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/notify`: the `Notifier` interface; built-in notifiers live in subpackages.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/notify/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- None recorded yet.

No implementation exists yet, so no test proves these yet: the feature that
implements one adds its test and names it here.

## Allowed imports
Design cell: `platform`, `domain`.

Enforced by `.go-arch-lint.yml` (components `notify` and `notify-impl`):
- `internal/notify` (the port) may import: `internal/platform`, `internal/domain`; and itself, from an external test package (`notify_test`).
- `internal/notify/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: allowed in the port and in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/notify/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 70%

## Gotchas
- None yet. Add to this list when something surprises you.
- Plugins for this port (`plugins/<port>/<name>/`) declare their configuration struct in `config.go` or `config_*.go` of their package. The docs-drift check (`scripts/docs_drift.py`, docs/dev/ci.md -> Contract checks) pairs only those files with `docs/plugins/<port>/<name>.md`; a struct elsewhere escapes it.
