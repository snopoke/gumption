# Gumption

Self-hosted observability for background task queues: Celery first, any queue
through an SDK. One Go binary, PostgreSQL + ClickHouse, and a React UI built
only on the public API. Design: [`docs/design.md`](docs/design.md).

**Status:** pre-alpha. The binary only prints its version so far; see `feature_list.json` for the plan.

## How this repository is run

Gumption is built and maintained by AI agents. Humans set direction, own the
contracts, and answer the questions in [`DECISIONS.md`](DECISIONS.md).

- Agents start at [`AGENTS.md`](AGENTS.md).
- The operating model is in [`docs/harness/`](docs/harness/README.md).
- Progress: [`claude-progress.md`](claude-progress.md).

## Development

The toolchain (Go, Node, Python, just, golangci-lint) is pinned in
[`mise.toml`](mise.toml). Install [mise](https://mise.jdx.dev), then:

```bash
./init.sh                     # install pinned tools, run `just check`
just check                    # every verification step (CI runs the same)
just run version              # go run ./cmd/gumption version
just --list                   # all recipes
```

`just check` includes `just lint`: golangci-lint with the strict preset in
[`.golangci.yml`](.golangci.yml). Beyond the standard linters it fails on
unchecked errors, gosec findings, non-exhaustive enum switches, `go`
statements outside `internal/platform` (tests may use them), functions and
function literals over 80 lines, and files over 500 lines. Function length is
counted the way funlen counts it: the lines after the `func` line, up to the
closing brace.

A `//nolint` has one accepted spelling, `//nolint:name[,name] // reason`
(lower-case names), and `scripts/check_nolint.py` rejects every other comment
that looks like a nolint directive. It also rejects `//nolint` for `funlen`,
`revive`, `gocritic`, `nolintlint` and `all`, any `//revive:` comment, and
line directives, so the size and goroutine rules are not suppressed in place.
A golangci-lint warning also fails the run. Some linters also honour comments
of their own (`#nosec`, `//exhaustive:ignore`, `//lint:ignore`); these are not
rejected yet (feature m0-013). Files with the standard
`Code generated ... DO NOT EDIT.` header are not linted.

`just lint-canaries` runs the real config against throwaway files, one per
rule the design names, and fails if a rule stops firing or a limit moves.
When a rule changes, its canary in `scripts/lint_canaries.py` changes with it.

If mise is not activated in your shell, prefix commands with `mise exec --`.
