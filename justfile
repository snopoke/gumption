# Task runner. `just check` is the single verification entry point: CI,
# init.sh and scripts/verify.sh all run it. List recipes with `just --list`.

set shell := ["bash", "-euo", "pipefail", "-c"]
set positional-arguments

version := `git describe --tags --always --dirty 2>/dev/null || echo dev`

# Show available recipes.
default:
    @just --list

# Run every verification step. Must stay green on main. The last two need
# the git history: the contract checks' base commit ($BASE_SHA, else the
# merge base with origin/main) and every commit for gitleaks.
check: harness web-deps gen-check fmt-check build vet lint lint-canaries arch arch-canaries contract-canaries test web-check contracts secrets

# Harness integrity: feature list, decisions, module docs (and its own tests).
harness:
    python3 scripts/check_harness.py
    python3 -m unittest discover -s scripts -p 'test_*.py' -q

# Fail if any Go file is not gofmt-formatted.
fmt-check:
    #!/usr/bin/env bash
    set -euo pipefail
    mapfile -d '' files < <({{just_executable()}} _go-files)
    [ "${#files[@]}" -eq 0 ] && exit 0
    unformatted="$(gofmt -l -- "${files[@]}")"
    if [ -n "$unformatted" ]; then echo "gofmt needed:"; echo "$unformatted"; exit 1; fi

# Format Go code in place.
fmt:
    #!/usr/bin/env bash
    set -euo pipefail
    mapfile -d '' files < <({{just_executable()}} _go-files)
    [ "${#files[@]}" -eq 0 ] && exit 0
    gofmt -w -- "${files[@]}"

# NUL-separated list of tracked and untracked (not ignored) Go files that exist.
[private]
_go-files:
    #!/usr/bin/env bash
    set -euo pipefail
    git ls-files -z --cached --others --exclude-standard -- '*.go' |
      while IFS= read -r -d '' f; do if [ -f "$f" ]; then printf '%s\0' "$f"; fi; done

# Regenerate code from its contracts. From api/openapi.yaml: the Go server
# stubs in internal/api/gen (config: api/oapi-codegen.yaml) and the
# TypeScript types of the web client in web/src/api/gen (openapi-typescript;
# needs `just web-deps`). From schema/postgres and the queries in
# internal/metastore/postgres/queries: the typed Go queries in
# internal/metastore/postgres/sqlcgen (sqlc; config: sqlc.yaml). From the
# Config struct in internal/platform: the configuration reference,
# docs/configuration.md (internal/platform/config/configref). Output directories are
# cleared first, so they hold generated files only. Commit the result.
gen:
    rm -rf internal/api/gen web/src/api/gen internal/metastore/postgres/sqlcgen
    mkdir -p internal/api/gen web/src/api/gen
    go tool oapi-codegen -config api/oapi-codegen.yaml api/openapi.yaml
    cd web && node_modules/.bin/openapi-typescript ../api/openapi.yaml --output src/api/gen/schema.gen.ts
    sqlc generate --file sqlc.yaml
    go run ./internal/platform/config/configref > docs/configuration.md.tmp || { rm -f docs/configuration.md.tmp; exit 1; }
    mv docs/configuration.md.tmp docs/configuration.md

# Fail if generated code differs from what `just gen` writes (hand edits,
# or a contract change without regenerating). Runs `just gen` on a
# temporary copy of the project; never modifies the project.
gen-check:
    python3 scripts/gen_check.py

# Compile everything; -o /dev/null so no binary lands in the repo.
build:
    go build -o /dev/null ./...

vet:
    go vet ./...

# Strict lint preset (.golangci.yml): errcheck, gosec, exhaustive switches, no
# naked goroutines outside internal/platform, functions over 80 lines, files
# over 500 lines. scripts/check_nolint.py rejects //nolint for the size and
# goroutine rules and linters' own suppression comments (#nosec, //gosec:,
# //exhaustive:, //lint:, //revive:, @contextcheck, //nozero, //bodyclose:).
# A golangci-lint warning (unknown linter, bad config) fails. --config names
# the config, so no other .golangci.* file can shadow it.
# scripts/lint_constraints.py then lints the files that `./...` skips (build
# tags, another GOOS/GOARCH) under a configuration that loads them, or fails
# naming any file it cannot load.
lint:
    #!/usr/bin/env bash
    set -euo pipefail
    # golangci-lint's cache does not notice a change to the ruleguard rules,
    # so give each version of the lint config its own cache.
    key="$(cat .golangci.yml tools/ruleguard/rules.go | sha256sum | cut -c1-16)"
    cache="${XDG_CACHE_HOME:-$HOME/.cache}/gumption-golangci-lint"
    export GOLANGCI_LINT_CACHE="$cache/$key"
    mkdir -p "$GOLANGCI_LINT_CACHE"
    find "$cache" -mindepth 1 -maxdepth 1 ! -name "$key" -exec rm -rf {} +
    status=0
    out="$(golangci-lint run --config .golangci.yml ./... 2>&1)" || status=$?
    printf '%s\n' "$out"
    if grep -Eq 'level=(warning|error)' <<<"$out"; then
      echo "lint: golangci-lint reported a warning or error (above)" >&2
      exit 1
    fi
    [ "$status" -eq 0 ] || exit "$status"
    mapfile -d '' files < <({{just_executable()}} _go-files)
    [ "${#files[@]}" -eq 0 ] && exit 0
    python3 scripts/lint_constraints.py "${files[@]}"
    python3 scripts/check_nolint.py "${files[@]}"

# Prove each lint rule still fires, on throwaway files outside the repo.
lint-canaries:
    python3 scripts/lint_canaries.py

# Module import rules (docs/design.md -> Modules and boundaries, ADR 0002),
# encoded in .go-arch-lint.yml. Fails on a forbidden import and on a Go file
# that belongs to no component. scripts/arch.py runs go-arch-lint once for the
# host and once more per build configuration (tags, GOOS/GOARCH) that the
# files behind build constraints need, so deep scan checks them too.
arch:
    python3 scripts/arch.py

# Prove .go-arch-lint.yml allows exactly what the design table allows, and
# that `just arch` checks packages whose files are all behind constraints.
arch-canaries:
    python3 scripts/arch_canaries.py

test:
    go test ./...

# Integration tests (build tag `integration`) against real PostgreSQL and
# ClickHouse servers that testcontainers starts in Docker, from the images
# and ClickHouse config of compose.yaml. Needs a running Docker daemon. Runs
# the unit tests too, with coverage of every package (-coverpkg=./...) written
# to .coverage/integration.out for `just coverage`.
test-integration:
    python3 scripts/coverage.py run --out .coverage/integration.out

# Coverage floors per module (90% domain, query, alerting, identity; 70%
# elsewhere) on the profile `just test-integration` wrote. With a git ref
# (`just coverage origin/main`), also fail if a module's coverage dropped
# against that commit, which is measured in a temporary worktree.
coverage base="":
    python3 scripts/coverage.py check .coverage/integration.out {{ if base != "" { "--base-ref " + quote(base) } else { "" } }}

# Contract checks against a base commit (default: $BASE_SHA, else the merge
# base with origin/main; CI passes the PR's base): no breaking change to the
# versioned API, and no contract change without its docs page. Both run even
# when the first fails. `just check` runs them (D-012); they need the base
# commit in the clone (CI: fetch-depth: 0). docs/dev/ci.md -> Contract checks.
contracts base="":
    #!/usr/bin/env bash
    set -uo pipefail
    status=0
    {{just_executable()}} api-breaking {{quote(base)}} || status=1
    {{just_executable()}} docs-drift {{quote(base)}} || status=1
    exit "$status"

# oasdiff: fail on a breaking change under /api/vN or /ingest/vN in
# api/openapi.yaml (docs/design.md -> API design).
api-breaking base="":
    python3 scripts/api_breaking.py {{ if base != "" { "--base " + quote(base) } else { "" } }}

# Fail when the API spec, the event schema, a plugin's config schema or the
# config struct changes without its docs page (Mechanical guardrails 10).
docs-drift base="":
    python3 scripts/docs_drift.py {{ if base != "" { "--base " + quote(base) } else { "" } }}

# Prove both contract checks still fail on a breaking change and on an
# undocumented contract change, in throwaway git repositories.
contract-canaries:
    python3 scripts/contract_canaries.py

# M0 exit gate: apply each guardrail's canary (a lint error, an oversized
# file, a forbidden import, a hand edit to generated code, an operation
# without a permission, an undocumented or breaking contract change, untested
# code, a committed token) to a clone of the project and require the gate
# that runs it (`just check`, or `just test-integration && just coverage`)
# to fail at that recipe. Slow (one `just check` per canary) and
# needs Docker, so not part of `just check`. `just canaries --only go-lint`,
# `--list`, `--report FILE`. docs/dev/ci.md -> Guardrail canaries.
canaries *args:
    python3 scripts/canaries.py "$@"

# Security scans (docs/design.md -> Mechanical guardrails 8): committed
# secrets, known-vulnerable Go code, and high or critical npm advisories.
# `just check` runs `secrets`; the other two need the network (vulnerability
# databases), so CI runs them in its `security` job and `just check` does not.
security: secrets vulncheck npm-audit

# gitleaks over the whole git history (false positives: .gitleaksignore),
# then a canary that proves gitleaks still fails on a committed token.
secrets:
    gitleaks git --no-banner --redact --exit-code 1 .
    python3 scripts/secrets_canary.py

# Known vulnerabilities in Go code the binary actually calls (go.mod tool).
vulncheck:
    go tool govulncheck ./...

# Fail on any npm advisory of high or critical severity in web/.
npm-audit: web-deps
    cd web && npm audit --audit-level=high

# Start the development databases (compose.yaml) and wait until healthy.
db-up:
    docker compose up -d --wait

# Stop the development databases; `just db-down -v` also deletes their data.
db-down *args:
    docker compose down "$@"

# Apply the migrations in schema/ to the development databases (or to the
# configured ones: $GUMPTION_CONFIG, $GUMPTION_POSTGRES_DSN,
# $GUMPTION_CLICKHOUSE_DSN; docs/configuration.md).
migrate:
    go run ./cmd/gumption migrate

# Install the web dependencies (npm ci) unless web/node_modules already
# matches web/package-lock.json and the pinned Node version.
web-deps:
    #!/usr/bin/env bash
    set -euo pipefail
    stamp=web/node_modules/.gumption-deps
    want="$(cat web/package.json web/package-lock.json | sha256sum | cut -c1-16) node $(node --version)"
    if [ "$(cat "$stamp" 2>/dev/null)" != "$want" ]; then
      (cd web && npm ci --no-audit --no-fund)
      echo "$want" > "$stamp"
    fi

# Every web check: types, lint (ESLint and dependency-cruiser), the lint
# canaries, unit tests, and the production build.
web-check: web-typecheck web-lint web-lint-canaries web-test web-build

# TypeScript strict, noUncheckedIndexedAccess (web/tsconfig.*.json).
web-typecheck: web-deps
    cd web && npm run --silent typecheck

# ESLint (no `any`, no non-null assertions, no network outside src/api, no
# inline disables) and dependency-cruiser (features do not import each other;
# only src/api reaches the network).
web-lint: web-deps
    cd web && npm run --silent lint

# Prove each web lint rule still fires, on throwaway copies of web/.
web-lint-canaries: web-deps
    cd web && npm run --silent lint-canaries

web-test: web-deps
    cd web && npm run --silent test

# Build the SPA into web/dist, which the binary embeds (web/embed.go).
web-build: web-deps
    cd web && npm run --silent build

# Smoke test in a real browser: build the SPA and the binary, start
# `gumption serve`, load the UI with Playwright and save a screenshot under
# web/test-results/. Needs Chromium (`npx playwright install chromium`, or
# PLAYWRIGHT_CHROMIUM_EXECUTABLE pointing at one).
e2e: web-build build-bin
    cd web && npm run --silent e2e

# Build the binary into bin/ with the version stamped. Run `just web-build`
# first to embed the web UI; without it the UI paths answer 503.
build-bin:
    go build -ldflags "-X main.version={{version}}" -o bin/gumption ./cmd/gumption

# Run the binary: `just run version`.
run *args:
    go run ./cmd/gumption "$@"
