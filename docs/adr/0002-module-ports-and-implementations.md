# ADR 0002: Module ports and implementations

- **Status:** proposed
- **Date:** 2026-12-07
- **Proposed by:** `sk/optimistic-babbage-w3x8lx` (feature m0-003)

## Context
`docs/design.md` → Modules and boundaries says each module is "a Go package
under `internal/` with a public interface file (`port.go`) and private
implementation", and the "May import" column distinguishes a module's port from
its adapters: `ingest` may import the "`eventstore` port", and `api` may import
"service ports only, never adapters".

go-arch-lint, which enforces the table (design → Mechanical guardrails 1),
works on whole Go packages. If a module's port and its adapter shared one
package, "may import the `eventstore` port" would also allow the ClickHouse
adapter, and the port-versus-adapter rule could not be enforced.

## Decision
1. The root package `internal/<m>` is the module's port: `port.go` and the
   types the port needs.
2. Implementations (adapters, built-in plugins, generated code, services)
   live in subpackages `internal/<m>/<sub>/...`.
3. `.go-arch-lint.yml` has two components per module: `<m>` (the root
   package) and `<m>-impl` (`internal/<m>/**`). Every module the design cell
   names is read as that module's port only, whether the cell says
   "`metastore` port" or just "`query`" or "`domain`". This is narrower than
   the design's wording, which qualifies some names with "port" and not
   others; it means no module ever imports another module's implementation.
   A port may also import itself, so that its external test package
   (`<m>_test`) can import it. An implementation may import its own module
   (port and every other implementation package) plus the ports its design
   cell names. `cmd/gumption` wires implementations together.
4. Every Go file is checked, test files included: `.go-arch-lint.yml` has no
   `exclude` or `excludeFiles`. `scripts/arch_canaries.py` rejects both,
   quoted or not, and any top-level key other than `version`, `workdir`,
   `allow`, `vendors`, `components` and `deps`.
5. The design's "`api`: service ports only" means the ports of `ingest`,
   `query`, `identity`, `alerting`, `notify` and `probes`
   (`API_SERVICE_PORTS` in `scripts/arch_canaries.py`), not the store ports
   `eventstore` and `metastore`. "`ingest` sink" (the `probes` cell) is read
   as the `ingest` port, where the `EventSink` interface lives.
6. Third-party modules: none in `platform` ("stdlib only") or `domain` (read
   from its Owns cell, "pure code, no I/O"; its May-import cell names only
   `platform`); allowed in every other module, port or implementation. The
   build-tagged lint rules under `tools/` may use only the ruleguard DSL, and
   the `cmd` component covers only `cmd/gumption/`.
7. A Go file outside every component fails `just arch`, so a new module, a
   `plugins/` directory or a new command needs an entry in the human-owned
   `.go-arch-lint.yml` first.
8. `scripts/arch_canaries.py` (in `just check`) reads the design table, runs
   the real config on a generated module in which every package (a port, an
   implementation and a nested implementation per module, each with an
   external test file) imports every other one, and fails unless the
   reported violations are exactly the ones the table predicts.

## Consequences
- The port-versus-adapter distinction in the design is enforced by CI.
- An agent working on module `<m>` reads `internal/<m>/AGENTS.md` and
  `port.go`; other modules never depend on its subpackages.
- A change to the design table without a matching change to
  `.go-arch-lint.yml` (or the reverse) fails `just check`.
- `plugins/<port>/<name>/` (design → Repository layout) has no component yet.
  The first plugin feature adds one, with the owner's review.
- Every module except `domain` is currently forbidden to import `platform`,
  as the table says. That conflicts with the rule that only `platform` may
  start goroutines (`tools/ruleguard/rules.go`), and with `api` needing
  `domain` types. DECISIONS.md D-011 asked the owner, who chose option C
  (2026-12-08): every module may import the `platform` port, and every module
  except `platform` the `domain` port. The design table now names both in
  each cell, so the canary matrix covers them like any other allowance.

## Alternatives considered
- One package per module, port and adapter together: matches the design's
  wording most literally, but the port-only rules in the table could not be
  enforced, so they would be suggestions (design → AI ownership: "a rule an
  agent can break without CI failing is treated as a suggestion").
- Adapters under `plugins/` only: the design puts the ClickHouse adapter and
  the built-in notifiers inside their modules (`eventstore`, `notify` "Owns"
  cells), so this would contradict the table.
- Declaring `<m>-impl` components only once a module has subpackages:
  go-arch-lint rejects a component whose glob matches nothing, but this would
  make the first adapter of every module a human-owned config change.
