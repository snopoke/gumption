# Gumption

Self-hosted observability for background task queues: Celery first, any queue
through an SDK. One Go binary, PostgreSQL + ClickHouse, and a React UI built
only on the public API. Design: [`docs/design.md`](docs/design.md).

**Status:** pre-alpha. `gumption serve` answers the health probes and serves a skeleton web UI, and `gumption migrate` applies the (still empty) database schema; see `feature_list.json` for the plan.

## How this repository is run

Gumption is built and maintained by AI agents. Humans set direction, own the
contracts, and answer the questions in [`DECISIONS.md`](DECISIONS.md).

- Agents start at [`AGENTS.md`](AGENTS.md).
- The operating model is in [`docs/harness/`](docs/harness/README.md).
- Progress: [`claude-progress.md`](claude-progress.md).

## Development

The toolchain (Go, Node, Python, just, golangci-lint, go-arch-lint, sqlc, gitleaks) is pinned in
[`mise.toml`](mise.toml). Install [mise](https://mise.jdx.dev), then:

```bash
./init.sh                     # install pinned tools, run `just check`
just check                    # every verification step (CI runs the same)
just run version              # go run ./cmd/gumption version
just run serve                # serve the API and web UI on :8080 (--listen ADDR to change)
just run config validate      # check the configuration and print it, secrets redacted
just run sim --duration=5s    # synthetic task events as NDJSON (docs/sim.md)
just gen                      # regenerate code from api/openapi.yaml and SQL queries, and docs/configuration.md; commit it
just db-up                    # start PostgreSQL and ClickHouse (compose.yaml)
just migrate                  # apply the migrations in schema/
just test-integration         # tests against real databases (testcontainers; needs Docker), with coverage
just coverage origin/main     # coverage floors per module; no drop against origin/main
just contracts                # oasdiff breaking-change check and docs drift against origin/main (also in just check)
just security                 # gitleaks (also in just check), govulncheck, npm audit (high+); needs the network
just web-build                # build the web UI into web/dist (embedded by go build)
just e2e                      # Playwright smoke test against the real binary
just --list                   # all recipes
```

Gumption is configured with one YAML file (`--config PATH` or
`$GUMPTION_CONFIG`) whose every key a `GUMPTION_*` environment variable can
override: see the [configuration reference](docs/configuration.md).

CI ([`.github/workflows/ci.yml`](.github/workflows/ci.yml), described in
[`docs/dev/ci.md`](docs/dev/ci.md)) runs `./init.sh`, the integration tests
with the coverage gate, the Playwright smoke test, the contract checks
(breaking API changes, docs drift) and the security scans on every PR; the required `verify` check passes only when all of them pass.

The API contract is [`api/openapi.yaml`](api/openapi.yaml) (conventions:
[`docs/api/conventions.md`](docs/api/conventions.md)). `just gen` writes the Go
server stubs into `internal/api/gen/` and the web client's TypeScript types
into `web/src/api/gen/`; `just check` runs `just gen-check`, which regenerates
on a temporary copy and fails if the committed code differs, or if a Go file
outside the generated directories claims the `Code generated ... DO NOT EDIT.`
header (lint skips such files).

### Databases

PostgreSQL and ClickHouse for development run from
[`compose.yaml`](compose.yaml) (ClickHouse with the low-memory configuration in
`deploy/clickhouse/`). Migrations are goose SQL files in `schema/postgres/` and
`schema/clickhouse/`, embedded in the binary and applied by
`gumption migrate` behind a PostgreSQL advisory lock. PostgreSQL queries are
generated with sqlc. Details: [`docs/dev/databases.md`](docs/dev/databases.md).

### Web UI

[`web/`](web/AGENTS.md) is a React 19 + TypeScript SPA (Vite, TanStack Router
and Query, Tailwind, shadcn/ui). It reaches the server only through the
client generated from the API contract. `just check` runs `just web-check`:
`tsc` (strict, `noUncheckedIndexedAccess`), ESLint (no `any`, no non-null
assertions, no `fetch` or other network globals outside `web/src/api/`, no
inline disables), dependency-cruiser (features do not import each other),
canaries proving those rules fire, Vitest, and the production build.
`go build` embeds `web/dist`; a binary built before `just web-build` serves
the API normally and answers UI paths with 503.

`just check` includes `just lint`: golangci-lint with the strict preset in
[`.golangci.yml`](.golangci.yml). Beyond the standard linters it fails on
unchecked errors, gosec findings, non-exhaustive enum switches, `go`
statements outside `internal/platform` (tests may use them), functions and
function literals over 80 lines, and files over 500 lines. Function length is
counted the way funlen counts it: the lines after the `func` line, up to the
closing brace.

A `//nolint` has one accepted spelling, `//nolint:name[,name] // reason`
(lower-case names), and it is the only accepted way to silence a finding.
`scripts/check_nolint.py` rejects every other comment that looks like a nolint
directive, and the comments some linters honour on their own, which name no
linter and give no reason: `#nosec` and `//gosec:` (gosec is also configured to
ignore them), `//exhaustive:`, `//lint:` (nilerr), `//revive:`,
`@contextcheck(`, `//nozero` (makezero) and `//bodyclose:`. A `//nolint` whose
reason mentions contextcheck must list contextcheck, because contextcheck
reads that as its own suppression, and a hand-written file may not contain
"Code generated" or "DO NOT EDIT", because unparam and revive then skip it. The
script also rejects `//nolint` for `funlen`, `revive`, `gocritic`,
`nolintlint` and `all`, and line directives, so the size and goroutine rules
are not suppressed in place. It errs towards rejecting: the same text inside
a string literal or prose (`"http://lint:8080"`) fails too, so rephrase it.
A golangci-lint warning also fails the run, and `just lint` passes
`--config .golangci.yml`, so no other `.golangci.*` file can replace the
config. Files with the standard `Code generated ... DO NOT EDIT.` header are
not linted; looser headers do not count.

`golangci-lint run ./...` only loads files that build on the host with no
build tags, so `just lint` then runs `scripts/lint_constraints.py`. For each Go
file the first run did not load (`//go:build prod`, `_windows.go`,
`_darwin_arm64.go`, `testdata/`), it picks a GOOS/GOARCH, CGO_ENABLED and the
fewest build tags that satisfy the file's constraints, confirms with `go list`
that this loads the file, and lints its package that way. A file nothing can
load (`//go:build linux && windows`, a GOOS the toolchain cannot target, a
nested module, or `//go:build ignore`, which cannot be set as a tag because the
standard library has ignored files of its own; give generators their own tag)
fails the run by name. `just arch` does the same for go-arch-lint's deep scan
(`scripts/arch.py`, below), except that a nested module fails with
go-arch-lint's own error. The ruleguard rules that `.golangci.yml`
loads are the one exception: they are linted as rules, not as code (as code,
every rule would be `unused`).

`just lint-canaries` runs the real config against throwaway files, one per
rule the design names, and fails if a rule stops firing or a limit moves.
When a rule changes, its canary in `scripts/lint_canaries.py` changes with it.

### Module boundaries

Each module under `internal/<m>/` has a port (the root package, `port.go`)
and implementations in subpackages
([ADR 0002](docs/adr/0002-module-ports-and-implementations.md)); read the
module's `AGENTS.md` before changing it. `just arch` runs go-arch-lint with
[`.go-arch-lint.yml`](.go-arch-lint.yml), which encodes the "May import" column
of `docs/design.md` → Modules and boundaries: a module may import only the
ports its row names, never another module's implementation, and a Go file that
belongs to no component fails. go-arch-lint's deep scan type-checks each
package for the host with no build tags, so `scripts/arch.py` runs it on a
copy where a package with no file for that configuration gets an empty stub,
then once more under each configuration (tags, GOOS/GOARCH, picked as `just
lint` picks them) that the files behind build constraints need. `just
arch-canaries` checks that the config allows exactly what the design table
allows, by running it on a generated module where every package imports every
other one, and that `just arch` catches a forbidden import or injection in a
package whose files are all behind constraints.

If mise is not activated in your shell, prefix commands with `mise exec --`.
