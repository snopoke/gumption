# m0-012 verification

## `just canaries` (scripts/canaries.py)

Run with `mise exec -- just canaries --report <file>` in a cloud sandbox
(4 CPUs, Docker started with `dockerd &`, database images pulled from
`mirror.gcr.io` and tagged as in `compose.yaml`). Every gate passed on the
unmodified clone (control), and every canary made its gate fail at the
expected recipe with the expected message. Total about 25 minutes. Run on a clean
tree at the final code commit.

Canary run on `576ec080b657` (2026-12-10 21:26 UTC).

| Canary | Gate | Result | Detail | Seconds |
| --- | --- | --- | --- | --- |
| control: check | `just check` | ok | passes unmodified | 160 |
| control: contracts | `just contracts <base>` | ok | passes unmodified | 0 |
| control: coverage | `just test-integration && just coverage` | ok | passes unmodified | 16 |
| control: coverage-base | `just test-integration && just coverage <base>` | ok | passes unmodified | 30 |
| control: secrets | `just secrets` | ok | passes unmodified | 2 |
| go-lint | `just check` | ok | `lint` failed with /errcheck/ | 30 |
| go-file-size | `just check` | ok | `lint` failed with /file-length-limit/ | 30 |
| go-func-size | `just check` | ok | `lint` failed with /funlen/ | 30 |
| gofmt | `just check` | ok | `fmt-check` failed with /gofmt needed/ | 27 |
| go-import-rule | `just check` | ok | `arch` failed with /shouldn't depend on \S*/internal/metastore/ | 41 |
| generated-drift | `just check` | ok | `gen-check` failed with /stale: internal/api/gen// | 29 |
| permission-test | `just check` | ok | `test` failed with /TestEveryOperationDeclaresPermission/ | 117 |
| web-lint | `just check` | ok | `web-lint` failed with /no-explicit-any/ | 125 |
| web-types | `just check` | ok | `web-typecheck` failed with /TS2532\|TS18048/ | 121 |
| web-file-size | `just check` | ok | `web-lint` failed with /max-lines(?!-per-function)/ | 122 |
| web-func-size | `just check` | ok | `web-lint` failed with /max-lines-per-function/ | 123 |
| web-import-rule | `just check` | ok | `web-lint` failed with /no-cross-feature/ | 120 |
| docs-drift | `just contracts <base>` | ok | `docs-drift` failed with /api/openapi\.yaml \(API contract\) changed, but docs/api/\* did not/ | 1 |
| oasdiff | `just contracts <base>` | ok | `api-breaking` failed with /api-path-removed-without-deprecation[^\n]*\n\s*in API GET /api/v1/zz-canaries/ | 1 |
| coverage-floor | `just test-integration && just coverage` | ok | `coverage` failed with /internal/domain: [0-9.]+% is under its 90% floor/ | 15 |
| coverage-drop | `just test-integration && just coverage <base>` | ok | `coverage` failed with /internal/api: [0-9.]+% dropped from [0-9.]+% at the base/ | 31 |
| secrets | `just secrets` | ok | `secrets` failed with /leaks found: [1-9]/ | 1 |

Earlier full runs: 20/20 on e504c67 (before `coverage-drop`), 22/22 on
26f42e6, and the round-3 reviewer's 22/22 on 576ec08.

A first run (on d2c7f11) found one canary defect, not a guardrail defect:
the Go function-size canary wrote an 81-line function counting signature
and braces, but funlen counts the body only (79 lines: under the limit), so
`lint` failed on `unused` instead of `funlen` and the runner reported the
mismatch. The canary now writes an 81-line body. The ESLint
`max-lines-per-function` rule counts from the signature to the closing
brace, so the web limit is two lines stricter than Go's; both canaries sit
one line over their rule's own counting.

## Web size limits

`web/eslint.config.js` now sets `max-lines` (500) and
`max-lines-per-function` (80), every line counted, as the m0-007 review
asked. `just web-lint-canaries` gained "file over 500 lines" and "function
over 80 lines" (21 cases). Manual boundary check: a 500-line file and a
function of 80 lines pass `eslint --max-warnings 0`.

## Unit tests

`scripts/test_canaries.py` (in `just harness`): the verdict logic (wrong
recipe, missing recipe line, wrong message, prefix recipe names), the
canary catalogue (unique names, known gates, every M0 guardrail recipe
covered, size canaries one over the limit), the clone (uncommitted edits,
deletions and untracked files mirrored, ignored files not, project left
untouched), and that every canary's edit anchors still exist in this
project.

## CI

Run 48643112362 on 576ec08: check, integration, e2e, security, contracts,
verify all green.

## Coverage at the gate (just test-integration && just coverage)

cmd/gumption 92.8%, internal/api 96.3%, internal/domain 98.5%,
internal/eventstore 72.9%, internal/metastore 79.6%, schema 83.3%, web
94.4%; total 93.0%.

## Review round 2 fix: vacuous messages

The round-2 reviewer found that the `secrets` message `/leaks found/` also
matched gitleaks' clean output ("no leaks found"). The message is now
`/leaks found: [1-9]/`, and every control fails if any canary's message of its
gate already matches the clean output (`vacuous()`, tested in
`scripts/test_canaries.py`). Re-run with every gate's control (the vacuity
check covers all 17 messages) plus the changed and coverage canaries:

Canary run on `aa1136cb9090` plus the uncommitted round-2 fix (the clone mirrors the working tree) (2026-12-10 20:42 UTC).

| Canary | Gate | Result | Detail | Seconds |
| --- | --- | --- | --- | --- |
| control: check | `just check` | ok | passes unmodified | 168 |
| control: contracts | `just contracts <base>` | ok | passes unmodified | 0 |
| control: coverage | `just test-integration && just coverage` | ok | passes unmodified | 16 |
| control: coverage-base | `just test-integration && just coverage <base>` | ok | passes unmodified | 32 |
| control: secrets | `just secrets` | ok | passes unmodified | 2 |
| go-lint | `just check` | ok | `lint` failed with /errcheck/ | 34 |
| docs-drift | `just contracts <base>` | ok | `docs-drift` failed with /api/openapi\.yaml \(API contract\) changed, but docs/api/\* did not/ | 1 |
| coverage-floor | `just test-integration && just coverage` | ok | `coverage` failed with /internal/domain: [0-9.]+% is under its 90% floor/ | 17 |
| coverage-drop | `just test-integration && just coverage <base>` | ok | `coverage` failed with /internal/api: [0-9.]+% dropped from [0-9.]+% at the base/ | 33 |
| secrets | `just secrets` | ok | `secrets` failed with /leaks found: [1-9]/ | 1 |
