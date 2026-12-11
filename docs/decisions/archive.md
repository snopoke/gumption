# Decided entries (archive)

Full text of every decided entry from `DECISIONS.md`, oldest first, moved here
when it was decided. `DECISIONS.md` keeps one line per decision. Append new
entries at the end; do not edit old ones.
### D-001 Licence
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/1
- **Raised:** 2026-11-26 by harness setup (from docs/design.md → Open questions)
- **Question:** Apache-2.0 or AGPL-3.0?
- **Options:** A) Apache-2.0: maximum adoption. B) AGPL-3.0: protects against closed hosted forks.
- **Recommendation:** A) Apache-2.0. The product's value is self-hosting by small teams; adoption matters more than hosted-fork protection at this stage.
- **Default until answered:** no LICENSE file; the repo stays private. Code headers carry no licence text.
- **Blocks:** m4-008 (release), and making the repository public.
- **Answer:** "Apache-2.0" (snopoke, 2026-11-26, https://github.com/snopoke/gumption/issues/1#issuecomment-7194023611). Applied: `LICENSE` (Apache-2.0 text) added; `docs/design.md` updated. Making the repository public remains the owner's action.

### D-003 Lite single-database mode in v1
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/3
- **Raised:** 2026-11-26 by harness setup (from docs/design.md → Open questions)
- **Question:** Should v1 include a PostgreSQL/TimescaleDB "lite" EventStore, or is ClickHouse a hard requirement?
- **Options:** A) ClickHouse required for v1. B) Add a lite mode in v1.
- **Recommendation:** A). Keep the EventStore port clean so a lite adapter can be added after 1.0.
- **Default until answered:** A). Nothing in Query or the API may depend on ClickHouse specifics (already enforced by module boundaries).
- **Blocks:** nothing yet.
- **Answer:** "B) Add a lite mode in v1." (snopoke, 2026-11-26, https://github.com/snopoke/gumption/issues/3#issuecomment-7194053262). Applied: feature m4-010 (lite PostgreSQL/TimescaleDB `EventStore`) added and made a dependency of the 1.0 gate m4-009; `docs/design.md` updated. ClickHouse stays the default.

### D-004 Worker actions
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/4
- **Raised:** 2026-11-26 by harness setup (from docs/design.md → Open questions)
- **Question:** Stay read-only forever, or add worker actions (revoke a run, purge a queue) behind a project-admin permission?
- **Options:** A) Read-only. B) Add actions after 1.0. C) Add actions in v1.
- **Recommendation:** B). Read-only keeps v1's risk and permissions simple.
- **Default until answered:** read-only; no feature in the backlog adds actions.
- **Blocks:** nothing.
- **Answer:** "A: read only" (snopoke, 2026-11-26, https://github.com/snopoke/gumption/issues/4#issuecomment-7194063887). Applied: `docs/design.md` non-goals say Conveyor stays read-only; no backlog feature adds worker actions.

### D-005 OpenTelemetry (OTLP) ingest
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/5
- **Raised:** 2026-11-26 by harness setup (from docs/design.md → Open questions)
- **Question:** Accept OTLP task spans as an ingest format in M4, or leave it to a community plugin?
- **Options:** A) Core feature in M4. B) Community plugin via the IngestDecoder port.
- **Recommendation:** B). Keep the IngestDecoder port stable and documented.
- **Default until answered:** B); no OTLP feature in the backlog.
- **Blocks:** nothing.
- **Answer:** "B" (snopoke, 2026-11-26, https://github.com/snopoke/gumption/issues/5#issuecomment-7194075105). Applied: OTLP is a community plugin on the `IngestDecoder` port; no OTLP feature in the backlog; `docs/design.md` updated.

### D-006 Pilot project and gate reviewer
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/6
- **Raised:** 2026-11-26 by harness setup (from docs/design.md → Open questions)
- **Question:** Which project is the pilot, and who on that team confirms each milestone gate?
- **Options:** name a project and a person.
- **Recommendation:** a Celery project you already operate, with a staging environment agents can point `conveyor sim`-style load at.
- **Default until answered:** agents build and verify against `conveyor sim` data; milestone gates m1-016, m2-008 and m3-009 stay `not_started`.
- **Blocks:** m1-016, m2-008, m3-009.
- **Answer:** "open-chat-studio, snopoke" (snopoke, 2026-11-26, https://github.com/snopoke/gumption/issues/6#issuecomment-7194101237). Applied: pilot project is open-chat-studio; snopoke confirms milestone gates m1-016, m2-008, m3-009 (their `human_gate` updated).

### D-007 Supported Celery matrix for 1.0
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/7
- **Raised:** 2026-11-26 by harness setup (from docs/design.md → Open questions)
- **Question:** Which Celery versions and pool types are supported in 1.0?
- **Options:** any subset of Celery 5.3 / 5.4 / 5.5 × prefork / threads / gevent / eventlet / solo.
- **Recommendation:** Celery 5.3, 5.4, 5.5 × prefork, threads, gevent, solo on Python 3.10–3.13. Drop eventlet (maintenance mode).
- **Default until answered:** the recommendation above.
- **Blocks:** nothing (m1-010 proceeds on the default).
- **Answer:** "Celery 5.3, 5.4, 5.5 × prefork, threads, gevent, solo on Python 3.10–3.13" (snopoke, 2026-11-26, https://github.com/snopoke/gumption/issues/7#issuecomment-7194113434). Applied: m1-010's matrix fixed to this; eventlet unsupported; `docs/design.md` updated.

### D-008 Accounts and credentials agents cannot create
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/8
- **Raised:** 2026-11-26 by harness setup
- **Question:** Which external accounts should exist, and where do their credentials live?
- **Options:** needed eventually: container registry (GHCR is free with the repo), PyPI and npm publishing (trusted publishing from GitHub Actions recommended, no long-lived tokens), image signing (keyless cosign via GitHub OIDC needs no secret).
- **Recommendation:** GHCR + PyPI/npm trusted publishing + keyless cosign. You only need to create the PyPI and npm projects once the name (D-002) is settled.
- **Default until answered:** agents build images and packages in CI but never publish.
- **Blocks:** m4-005 publishing, m4-008.
- **Answer:** "GHCR + PyPI/npm trusted publishing + keyless cosign." (snopoke, 2026-11-26, https://github.com/snopoke/gumption/issues/8#issuecomment-7194133018). Applied: m4-005 and m4-008 gates updated. Publishing stays off until D-002 is settled and the owner creates the PyPI/npm projects; no long-lived tokens.

### D-009 How agent sessions are started and what they may spend
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/9
- **Raised:** 2026-11-26 by harness setup
- **Question:** What runs agents continuously, and with what budget and concurrency?
- **Options:** A) A recurring Claude Code cloud scheduled task that starts a fresh session every N hours to pick up the next feature, plus a reviewer session per PR. B) The Claude Code GitHub Action (`anthropics/claude-code-action`) triggered by issues/PRs and a schedule; needs an `ANTHROPIC_API_KEY` repo secret. C) Manual: you start sessions when you want progress.
- **Recommendation:** start with A) at 1–2 builder sessions at a time while M0 is in flight (M0 changes CI and architecture rules, which you must approve anyway), then add B) for automated PR review once CI exists (m0-009).
- **Default until answered:** C).
- **Blocks:** autonomy only; no feature.
- **Answer:** "C for now, moving to A once proven" (snopoke, 2026-11-26, https://github.com/snopoke/gumption/issues/9#issuecomment-7194163351). Applied: sessions are started manually by the owner for now; a recurring cloud scheduled task (A) comes later at the owner's call. Agents must not set up scheduling themselves.

### D-010 Enforce human review on human-owned paths
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/10
- **Raised:** 2026-11-26 by harness setup
- **Question:** Turn on branch protection for `main` so CODEOWNERS review is required on human-owned paths and CI must pass?
- **Options:** A) Yes (repo Settings → Branches → require PR, require status checks, require review from Code Owners). B) No.
- **Recommendation:** A). Without it, `.github/CODEOWNERS` is advisory and agents could merge contract changes unreviewed. Agents cannot change repository settings.
- **Default until answered:** agents never merge PRs that touch human-owned paths; they request review and wait.
- **Blocks:** nothing.
- **Answer:** "A: I have turned on branch protection" (snopoke, 2026-11-26, https://github.com/snopoke/gumption/issues/10#issuecomment-7194174971). Applied: CODEOWNERS review and CI are now enforced on `main`; agents still never merge PRs that touch human-owned paths.

### D-002 Product name
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/2
- **Raised:** 2026-11-26 by harness setup (from docs/design.md → Open questions)
- **Question:** Keep "Conveyor" after a collision check, or rename?
- **Options:** A) Keep. B) Rename (agents can research and shortlist names on request).
- **Recommendation:** Let an agent run the collision check (GitHub, PyPI, npm, Docker Hub, trademarks) and report back here before M1 ends; renaming later costs more.
- **Default until answered:** use "conveyor" everywhere (Go module path, package names, image names); keep it in as few places as practical.
- **Blocks:** m4-008 (release) and any package publishing.
- **Answer:** B) rename to "Gumption". Given by the owner (snopoke) directly in the Claude Code session on 2026-11-26, after the collision check posted on the issue (https://github.com/snopoke/gumption/issues/2#issuecomment-7194266748). Applied: every product name and identifier in docs, harness and backlog renamed (Gumption / gumption / GUMPTION_*), Go module path `github.com/snopoke/gumption`, binary `cmd/gumption`. Registry check 2026-11-26: `gumption` and `gumption-celery` free on PyPI, `gumption` free on npm; Docker Hub and trademarks not checked. The owner renamed the GitHub repository to `snopoke/gumption` the same day, and links were updated. Package names registered by the owner on 2026-11-26: PyPI `gumption` (0.0.1 placeholder) and npm `gumption` (0.0.0-stage placeholder, maintainer snopoke). Still unregistered: PyPI `gumption-celery` (needed for m1-010's package, or ship the Celery integration as an extra of `gumption`). Trusted-publisher configuration is set up when the release workflow exists (m4-008). Historical text in this file and in the progress log keeps the old name.

### D-011 Which modules may every module import?
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/22
- **Raised:** 2026-12-07 by `sk/optimistic-babbage-w3x8lx` (m0-003)
- **Question:** Should `platform` (and `domain`) be importable by modules whose "May import" cell in `docs/design.md` → Modules and boundaries does not name them?
- **Options:** A) Keep the table as written: only `domain` imports `platform`; `api` imports service ports only, not `domain`. B) `platform` may be imported by every module (logging, clock, IDs, supervised goroutines). C) B, and `domain` may be imported by every module except `platform` (so `api` can name the domain types its service ports use).
- **Recommendation:** C. The table conflicts with itself today: only `platform` may start goroutines (`tools/ruleguard/rules.go`, design → Mechanical guardrails 2), yet `ingest` (batching) and `probes` (scheduled sampling) may not import `platform`; and `api` maps service ports whose signatures use `domain` types. C changes `docs/design.md` and `.go-arch-lint.yml` (both human-owned) by one line each (`commonComponents`).
- **Default until answered:** A, the table as written, enforced by `.go-arch-lint.yml` and checked by `scripts/arch_canaries.py`. Nothing imports `platform` yet, so nothing is blocked.
- **Blocks:** nothing yet. Likely first needed by m0-006 (the generated `api` server may need `domain` types) or m1-001/m1-003 (config, logging and batching goroutines outside `platform`).
- **Answer:** "C" (snopoke, 2026-12-08, https://github.com/snopoke/gumption/issues/22#issuecomment-7525151534). Applied on `claude/m0-006-1796775594` (m0-006): each "May import" cell of `docs/design.md` → Modules and boundaries now names `platform` (every module but `platform`) and `domain` (every module but `platform` and `domain`); `.go-arch-lint.yml` lists both ports for every module and implementation; `scripts/arch_canaries.py` reads named modules in the `api` cell; ADR 0002 updated. The canary predicts 1841 forbidden imports (was 1901).

### D-012 Guardrails that `just check` does not run
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/40
- **Raised:** 2026-12-10 by sk/awesome-euler-75avwo (m0-012 review)
- **Question:** `docs/design.md` -> Mechanical guardrails says every guardrail is "run by `just check` and in CI", and m0-012 says "`just check` runs every guardrail"; today contract checks, coverage, integration and e2e tests, and the security scans run only in CI jobs (`just contracts`, `just test-integration && just coverage`, `just e2e`, `just security`). Which should change, the code or the design text?
- **Options:** A) Amend design.md: guardrails run by `just check` or by a named CI job, each proven by `just canaries`; nothing moves. B) Move the offline, cheap ones into `just check` (`just contracts` against the merge base with `origin/main`, gitleaks via `just secrets`); amend design.md for the rest (Docker, a browser, or the network: coverage, integration, e2e, govulncheck, npm audit). C) Put everything in `just check`, so it needs Docker, Chromium and the network locally.
- **Recommendation:** B. Contracts and gitleaks are seconds and offline, so a local `just check` catches them before CI; the rest need infrastructure many sessions lack, and CI's `verify` job already blocks on them.
- **Default until answered:** A (the current split). `just canaries` proves each gate end to end; m0-012 proceeds on it.
- **Blocks:** nothing yet.
- **Answer:** "B" (snopoke, 2026-12-11, https://github.com/snopoke/gumption/issues/40#issuecomment-7626068538). Applied on sk/awesome-euler-gd5xs6 (m1-002 PR): `just check` now also runs `contracts` (against `$BASE_SHA`, else the merge base with origin/main) and `secrets` (gitleaks); CI's `check` job fetches the full history and sets `BASE_SHA`; the separate `contracts` job is gone and `security` runs only govulncheck and npm audit; `scripts/canaries.py` proves docs-drift, oasdiff and secrets through `just check`; docs/design.md -> Mechanical guardrails and docs/dev/ci.md amended for the guardrails that stay CI-only (coverage, integration, e2e, govulncheck, npm audit).

### D-013 Accept ADR 0002 and ADR 0003
- **Status:** decided
- **Issue:** https://github.com/snopoke/gumption/issues/41
- **Raised:** 2026-12-10 by sk/awesome-euler-75avwo (M0 gate review)
- **Question:** ADR 0002 (module ports and implementations) and ADR 0003 (migrations embedded by cmd) are still `Status: proposed`, but all of M0 is built on them and their rules are enforced by `.go-arch-lint.yml`. Accept them?
- **Options:** A) Accept both (agents set `Status: accepted` with a link to the answer). B) Accept one, revise the other (say what). C) Reject (the code and lint config change to match).
- **Recommendation:** A: the code, the arch config and the canaries already follow them, and M0 passed review on that basis.
- **Default until answered:** build as if accepted; nothing changes either ADR's text.
- **Blocks:** nothing yet.
- **Answer:** "A" (snopoke, 2026-12-11, https://github.com/snopoke/gumption/issues/41#issuecomment-7626047584). Applied on sk/awesome-euler-gd5xs6 (m1-002 PR): both ADRs set to `Status: accepted` with a link to the answer.
