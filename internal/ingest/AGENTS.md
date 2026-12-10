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
- One bad event never fails a whole batch (design → Wire protocol). No test yet: the intake feature adds it.
- The wire contract and the validator ingest will call agree: `schema_agreement_test.go` checks `schema/event.v1.json` (via `github.com/santhosh-tekuri/jsonschema/v6`, date-time assertion on) and `domain.ParseEvent` on every fixture in `schema/fixtures/` and on about 24,000 single-field mutations of the small valid fixtures (`TestSchemaAndDomainAgreeOnHugeExponents` adds the ~1 MB numbers at the validator's exponent limit).

## Allowed imports
Design cell: `platform`, `domain`, `eventstore` port, `metastore` port.

Enforced by `.go-arch-lint.yml` (components `ingest` and `ingest-impl`):
- `internal/ingest` (the port) may import: `internal/platform`, `internal/domain`, `internal/eventstore`, `internal/metastore`; and itself, from an external test package (`ingest_test`).
- `internal/ingest/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: allowed in the port and in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/ingest/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 70%

## Gotchas
- `schema_agreement_test.go` tests a domain rule from here because domain may not import third-party modules (m0-004). Keep it here when the intake code arrives.
- Plugins for this port (`plugins/<port>/<name>/`) declare their configuration struct in `config.go` or `config_*.go` of their package. The docs-drift check (`scripts/docs_drift.py`, docs/dev/ci.md -> Contract checks) pairs only those files with `docs/plugins/<port>/<name>.md`; a struct elsewhere escapes it.
