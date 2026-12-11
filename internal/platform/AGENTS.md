# platform

## Purpose
Owns: Config, logging, self-metrics, clock, ID generation (docs/design.md → Modules and boundaries).

Status: configuration implemented (m1-001). Logging, self-metrics, clock, ID
generation and goroutine supervision are not built yet; the feature that
first needs one adds it.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/platform`: configuration loading, the structured logger, self-metrics, the Clock and ID generators (UUIDv7), and the supervised goroutine helpers every other module uses instead of a bare `go` statement.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/platform/`, which only this module
and `cmd/gumption` may import (ADR 0002).

Configuration (m1-001):
- Port, `config.go`: `Config` and its section structs (one field per key,
  tags `config`, `doc`, `secret`), `DefaultConfig()`, `ConfigKeys()` (path,
  env var, type, default; `Field`/`Format` reach a key's value). Other
  modules receive `Config` (or a section) from cmd; they never load it.
- Implementation, `internal/platform/config/` (only cmd imports it):
  `Load([]Setting)` applies defaults, then the settings in order (callers pass
  file, then `EnvSettings(os.Environ())`, then flags), then `validate`; every
  problem comes back at once in a `*config.Error`, each with its origin.
  `Effective.WriteYAML`, `Values`, `Redact` print with secrets redacted.
  `WriteReference` writes `docs/configuration.md` (`config/configref`, run by
  `just gen`).
- The YAML file itself is parsed in `cmd/gumption/config.go`, which may use a
  third-party parser (go.yaml.in/yaml/v3), into `[]config.Setting`. This
  module stays stdlib-only.

## Contracts
The configuration struct lives in `config.go`, its loader under `config/`.
Those are the paths the docs-drift check (`scripts/docs_drift.py`) pairs with
`docs/configuration.md`, which is generated from the struct: after a change,
run `just gen` and commit the page (`just gen-check` fails otherwise).

Adding a key: add the field with `config` and `doc` tags (and `secret:"true"`
for anything sensitive), its default in `DefaultConfig`, its rules in
`validate` (`config/load.go`), a test, and run `just gen`. Its environment variable is
derived from the path (`GUMPTION_<SECTION>_<KEY>`); `TestConfigKeys` fails if
two keys share one or a key takes `GUMPTION_CONFIG`.

## Invariants
- Imports only the Go standard library (no third-party module, no other internal module). Enforced by `.go-arch-lint.yml`.
- The only package allowed to contain `go` statements (`.golangci.yml` ruleguard exemption); every goroutine it starts is owned, recovers panics, and stops on shutdown.

- Configuration values never leak secrets: `TestRedact`,
  `TestLoadConfigReportsEveryProblem` (no secret in errors),
  `TestConfigValidateRejectsInvalidFiles` in cmd/gumption.
- Precedence defaults < file < environment < flags:
  `TestLoadConfigPrecedence`, `TestFlagsOverrideEnvironmentAndFile`.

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
- An empty `GUMPTION_*` variable counts as unset (so `GUMPTION_X=` in a
  compose file does not blank a key). A YAML key with no value keeps its
  default.
- `GUMPTION_*` variables that are not keys are ignored, because commands
  have their own (`GUMPTION_CONFIG`, `GUMPTION_INGEST_KEY`); a typo in a
  variable name is therefore silent, while a typo in the file is an error.
- The import cell says "stdlib only": a third-party library here needs an ADR and a change to `.go-arch-lint.yml` (human-owned).
