# Continuous integration

[`.github/workflows/ci.yml`](../../.github/workflows/ci.yml) runs on every
pull request and every push to `main`. Each job calls a `just` recipe, so
anything CI does can be run locally the same way.

| Job | Runs | Fails when |
| --- | --- | --- |
| `check` | `./init.sh` → `just check`, full history, with `BASE_SHA` = the PR's base (the first parent of the merge commit CI checks out; on a push to `main`, the previous tip) | any guardrail in `just check` fails (harness, gen-check, gofmt, build, vet, lint, arch, canaries, unit tests, web checks, the contract checks below, gitleaks) |
| `integration` | `just test-integration`, then `just coverage <base sha>` | an integration test fails (real PostgreSQL and ClickHouse via testcontainers), a module is under its coverage floor, or a module's coverage dropped against the PR's base |
| `e2e` | `npx playwright install --with-deps chromium`, `just e2e` (needs Docker: `web/e2e/serve.sh` starts throwaway PostgreSQL and ClickHouse containers) | the Playwright smoke test fails (sign-up, login, light and dark, any console error). The screenshots are kept as the `e2e-screenshots` artifact |
| `security` | `just vulncheck npm-audit` | govulncheck finds a vulnerability in Go code the binary calls, or `npm audit` reports a high or critical advisory in `web/` |
| `verify` | after all of the above | any of them did not succeed (failed, cancelled or skipped) |

`verify` is the only required status check (the "main require pr" ruleset on
`main`, decided in D-010). It depends on every other job, so a new job is
required as soon as it is added to its `needs` list; no repository setting
changes. A new job must be added there.

The workflow is human-owned (`.github/` in `.github/CODEOWNERS`): a PR that
changes it is merged by the owner.

## Coverage

`scripts/coverage.py` implements `docs/design.md` → Mechanical guardrails 6.

- `just test-integration` runs every Go test, unit and integration, with
  `-coverpkg=./...`, so a statement counts as covered when any package's test
  runs it, and writes `.coverage/integration.out`.
- `just coverage` groups that profile by module: `internal/<name>`,
  `cmd/<name>`, `plugins/<port>/<name>`, or the first directory (`web`,
  `schema`). Generated files (`Code generated ... DO NOT EDIT.`) are left out.
  Floors: 90% for `internal/domain`, `internal/query`, `internal/alerting`,
  `internal/identity`; 70% for every other module. A module with no
  statements has no floor.
- `just coverage <ref>` also checks out `<ref>` into a temporary git
  worktree, runs the same tests there, and fails if any module's coverage,
  rounded to one decimal, is lower than at `<ref>`. CI passes the PR's base
  commit; locally use `just coverage origin/main`. A new module needs only its
  floor. The total is reported but not compared, because a new module that
  meets its floor can lower the average.

The table goes to the job summary of the `integration` job. To fix a
failure, add tests for the uncovered code; never lower a floor (it is a
`docs/design.md` rule).

## Contract checks

`just contracts [base]` runs two checks against a base commit: the `--base`
argument, else `$BASE_SHA`, else the merge base of `HEAD` and `origin/main`
(`scripts/contract_base.py`). `just check` runs them (D-012), so they need
that commit in the clone: a normal clone with `origin/main` has it, and CI's
`check` job fetches the full history (`fetch-depth: 0`) and sets `BASE_SHA`.
A base that cannot be found fails the check; it never passes silently.

- **Breaking API changes** (`just api-breaking`, `scripts/api_breaking.py`):
  oasdiff (pinned in `mise.toml`) fails on a breaking change to a path under
  `/api/vN/` or `/ingest/vN/` in `api/openapi.yaml`. oasdiff reads
  `.oasdiff.*` files and `$OASDIFF_CONFIG`; the script runs it in an empty
  temporary directory without that variable, so no file in the repo can
  switch it off. What counts as breaking, and the two ways through it, are in
  [`docs/api/conventions.md`](../api/conventions.md) → Compatibility.
- **Docs drift** (`just docs-drift`, `scripts/docs_drift.py`), design
  guardrail 10: a changed contract file needs a change (edit, add or delete)
  to its docs in the same diff. The working tree is compared, so uncommitted
  edits to tracked files count locally (a new file counts once it is `git
  add`ed). `*_test.go` files are not contracts.

  | Contract | Changed file | Docs that must change |
  | --- | --- | --- |
  | API | `api/openapi.yaml` | any page under `docs/api/` |
  | Event protocol | `schema/event.vN.json` | `docs/protocol/event-vN.md` |
  | Plugin configuration schema | `plugins/<port>/<name>/config.go`, `config_*.go` | `docs/plugins/<port>/<name>.md` |
  | Configuration keys | `internal/platform/config.go`, `config_*.go`, `internal/platform/config/**.go` | `docs/configuration.md` |
  | Environment keys | a `GUMPTION_*` key added to or removed from non-test Go code (compared as the set of keys at the base and now) | a changed line that names that key in `README.md` or a page under `docs/`, except the records (`docs/progress/`, `docs/evidence/`, `docs/decisions/`, `docs/adr/`, `docs/harness/`, `docs/features/`) |

  The environment-key rule covers keys that are Go literals, such as
  `GUMPTION_INGEST_KEY` (`gumption sim`) and `GUMPTION_CONFIG`. The
  environment variables of configuration keys are derived from the config
  struct (m1-001), so the configuration-keys rule covers them, and
  `docs/configuration.md` is generated from that struct (`just gen`, checked
  by `just gen-check`). A rename counts as one removal and one
  addition; moving a key between files changes nothing. Command-line flags
  are not configuration keys (design: the YAML file plus `GUMPTION_*`
  variables) and are not checked.

  A plugin declares its configuration struct in `config.go` (or `config_*.go`)
  of its package, and the configuration struct lives in those
  `internal/platform` files, so the check sees every change to them. A
  feature that puts a contract somewhere else adds a rule to `RULES`, with a
  test.

`just contract-canaries` (`scripts/contract_canaries.py`, part of `just
check`) proves both still fire: in throwaway git repositories it applies four
breaking changes to the project's own spec (plus a synthetic versioned
endpoint) and requires `api-breaking` to fail, with three controls that must
pass, changes one contract file per docs-drift rule without and then with
its docs, and renames an environment key without and then with a docs line. `scripts/test_contract_checks.py` covers the base resolution, the
rules, and that a weakened oasdiff call or a dropped rule turns the canaries
red.

## Security scans

- **gitleaks** (`just secrets`, pinned in `mise.toml`) scans every commit
  (`fetch-depth: 0`). A finding that is not a secret goes in
  [`.gitleaksignore`](../../.gitleaksignore) as its fingerprint, with a
  comment saying why; that file is human-owned. A real secret must be
  rotated, not ignored: removing it from the branch does not remove it from
  the history. `scripts/secrets_canary.py` then commits a freshly generated
  GitHub token to a throwaway repository that holds the project's
  `.gitleaks.toml` and `.gitleaksignore` (if present), and requires gitleaks
  to fail on it, so a config that allowlists everything turns it red
  (`scripts/test_secrets_canary.py`). Both files are human-owned. Inline
  `gitleaks:allow` comments also silence a finding; reviewers reject them.
- **govulncheck** (`just vulncheck`, a `tool` in `go.mod`) reports only
  vulnerabilities in functions the code can reach. Fix by upgrading the
  module (`go get <module>@<fixed version>`).
- **npm audit** (`just npm-audit`) fails on high and critical advisories,
  dependencies and devDependencies alike. Fix with `npm update` or an
  `overrides` entry in `web/package.json`.

`just check` runs gitleaks (D-012). govulncheck and npm audit need the
network (vulnerability databases), so they are not part of `just check`; CI's
`security` job runs them.

## Proving a red check blocks

A deliberately failing PR showed the checks going red; its link is in the
`evidence` of feature m0-009 in `feature_list.json`. No red PR has been run
for the contract checks yet: `just contract-canaries` and the manual canaries
in [`docs/evidence/m0-010/verification.md`](../evidence/m0-010/verification.md)
show them failing, and CI's `check` job runs the same recipes.

## Guardrail canaries

`just canaries` (`scripts/canaries.py`) is the M0 exit gate's proof that
every guardrail fails the gate that runs it, end to end. The rule canaries
above (`lint-canaries`, `arch-canaries`, `contract-canaries`,
`web-lint-canaries`, the secrets canary) prove each rule fires on a throwaway
file; this one proves the rule is still wired into the real command. For each
canary it clones the project (HEAD plus the working tree as it is on disk,
committed in the clone), commits one violation, and runs the gate:

| Gate | Canaries (the recipe that must fail) |
| --- | --- |
| `BASE_SHA=<base> just check` | `docs-drift` (`docs-drift`: an API change without a `docs/api/` change); `oasdiff` (`api-breaking`: a versioned endpoint removed; the base adds it); `secrets` (`secrets`: a committed, freshly generated GitHub token); `go-lint`, `go-file-size`, `go-func-size` (`lint`); `gofmt` (`fmt-check`); `go-import-rule` (`arch`); `generated-drift` (`gen-check`); `permission-test` (`test`: an operation without `x-permission`, regenerated); `web-lint`, `web-file-size`, `web-func-size`, `web-import-rule` (`web-lint`); `web-types` (`web-typecheck`) |
| `just test-integration && just coverage [<base>]` | `coverage-floor` (2,000 untested statements in `internal/domain`); `coverage-drop` (4 untested statements in `internal/api`, still above its floor, measured against the base) |

A canary passes only when its gate exits non-zero, just reports the expected
recipe as failed, and the output names the guardrail's message, so a gate
that fails earlier for another reason does not count. Each gate also runs
once on the unmodified clone and must pass. `just canaries --list` lists
them, `--only NAME,...` runs a subset (with its controls), `--report FILE`
writes a Markdown table. It runs `just check` once per canary (about 25
minutes in all) and needs Docker for the coverage canary, so it is not part
of `just check` or CI; run it after changing a gate's wiring (the justfile,
a check script, a lint config) and at each milestone gate. The M0 run is in
[`docs/evidence/m0-012/`](../evidence/m0-012/).

Guardrails without an end-to-end canary, and where they are proven instead:

| Guardrail | Proven by |
| --- | --- |
| 4: event-schema compatibility against recorded fixtures | `internal/domain/fixtures_test.go` and `internal/ingest/schema_agreement_test.go` run in `just test`; no canary breaks them. The SDK-version fixtures wait on the first released SDK. |
| 5: integration and Playwright tests | CI's `integration` and `e2e` jobs; the m0-009 red PR showed a failing job blocks `verify`. |
| 5: golden-file tests for generated ClickHouse queries, plugin conformance suites | Not built (no query builder or plugins yet). |
| 7: performance gates | Not built (no benchmark suite yet). |
| 8: govulncheck, npm audit | CI's `security` job; no canary (it would need a known-vulnerable dependency and the network). |

Per D-012 (B), `just check` runs every guardrail that is offline and
cheap; those that need Docker, a browser or the network (coverage and
integration tests, e2e, govulncheck, npm audit) run in named CI jobs that
`verify` requires. Each feature that adds a guardrail adds its canary here.
