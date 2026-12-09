# Continuous integration

[`.github/workflows/ci.yml`](../../.github/workflows/ci.yml) runs on every
pull request and every push to `main`. Each job calls a `just` recipe, so
anything CI does can be run locally the same way.

| Job | Runs | Fails when |
| --- | --- | --- |
| `check` | `./init.sh` → `just check` | any guardrail in `just check` fails (harness, gen-check, gofmt, build, vet, lint, arch, canaries, unit tests, web checks) |
| `integration` | `just test-integration`, then `just coverage <base sha>` | an integration test fails (real PostgreSQL and ClickHouse via testcontainers), a module is under its coverage floor, or a module's coverage dropped against the PR's base |
| `e2e` | `npx playwright install --with-deps chromium`, `just e2e` | the Playwright smoke test fails (light and dark, any console error). The screenshots are kept as the `e2e-screenshots` artifact |
| `security` | `just security` | gitleaks finds a secret anywhere in the git history, govulncheck finds a vulnerability in Go code the binary calls, or `npm audit` reports a high or critical advisory in `web/`; or the secrets canary shows gitleaks no longer fails on a committed token |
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

These need the network (vulnerability databases), so they are not part of
`just check`.

## Proving a red check blocks

A deliberately failing PR showed the checks going red; its link is in the
`evidence` of feature m0-009 in `feature_list.json`.
