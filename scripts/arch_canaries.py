#!/usr/bin/env python3
"""Prove that .go-arch-lint.yml allows exactly the imports docs/design.md allows.

docs/design.md -> Modules and boundaries has a "May import" column. This
script reads that table, builds a throwaway Go module in which every module's
port and implementation package imports every other module's port and
implementation (plus a third-party package), runs go-arch-lint with the real
.go-arch-lint.yml on it, and compares the reported violations with the ones
the table predicts. Any difference fails: a missing violation means the
config is looser than the design, an extra one means it is stricter.

It also checks that a Go file outside every component (a new internal/
module, a plugins/ directory) is reported, and that the directories under
internal/ are exactly the modules of the table.

The layout rules come from docs/adr/0002-module-ports-and-implementations.md:
the root package internal/<m> is the port, subpackages are implementations,
an implementation may import its own module, and only cmd/ wires
implementations together.

Run by `just arch-canaries` (part of `just check`).
"""

from __future__ import annotations

import json
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
MODULE_PATH = "github.com/snopoke/gumption"
VENDOR_IMPORT = "example.org/thirdparty/lib"

# The api cell says "service ports only, never adapters" without naming them.
# These are the modules whose port is a service the api maps to. A change here
# is an architecture change: it needs an ADR and the owner's review.
API_SERVICE_PORTS = ("ingest", "query", "identity", "alerting", "notify", "probes")

# Rows of the table that are not Go modules under internal/.
NON_GO_ROWS = ("web",)

ROW = re.compile(r"^\|\s*`(?P<name>[a-z]+)`\s*\|(?P<owns>[^|]*)\|(?P<may>[^|]*)\|\s*$")


class Rules:
    """What each module may import, read from the design table."""

    def __init__(self, deps: dict[str, tuple[str, ...]], vendor_free: frozenset[str]):
        self.deps = deps
        self.vendor_free = vendor_free

    @property
    def modules(self) -> list[str]:
        return list(self.deps)


def parse_design(text: str) -> Rules:
    """Parse the Modules and boundaries table into Rules."""
    section = text.split("### Modules and boundaries", 1)
    if len(section) != 2:
        raise ValueError("docs/design.md: no '### Modules and boundaries' section")
    body = section[1].split("\n### ", 1)[0]
    rows = [m for m in (ROW.match(line) for line in body.splitlines()) if m]
    names = [r["name"] for r in rows if r["name"] not in NON_GO_ROWS]
    if not names:
        raise ValueError("docs/design.md: Modules and boundaries table has no module rows")
    deps: dict[str, tuple[str, ...]] = {}
    vendor_free: set[str] = set()
    for r in rows:
        name, owns, may = r["name"], r["owns"].strip(), r["may"].strip()
        if name in NON_GO_ROWS:
            continue
        if name == "api":
            if "service ports only" not in may:
                raise ValueError(f"docs/design.md: api cell changed ({may!r}); update API_SERVICE_PORTS")
            deps[name] = API_SERVICE_PORTS
            continue
        if may == "stdlib only":
            deps[name] = ()
            vendor_free.add(name)
            continue
        named = tuple(re.findall(r"`([a-z]+)`", may))
        unknown = [n for n in named if n not in names]
        if unknown or not named:
            raise ValueError(f"docs/design.md: {name}: cannot read 'May import' cell {may!r}")
        deps[name] = named
        if "no I/O" in owns:
            vendor_free.add(name)
    return Rules(deps, frozenset(vendor_free))


def port_pkg(m: str) -> str:
    return f"{MODULE_PATH}/internal/{m}"


def impl_pkg(m: str) -> str:
    return f"{MODULE_PATH}/internal/{m}/impl"


TOOLS_FILE = "/tools/extra/extra.go"


# Packages of each module in the matrix: the port (root), an implementation
# one level down and one nested two levels down.
SUBPACKAGES = ("", "/impl", "/adapter/nested")


def module_pkgs(m: str) -> list[str]:
    return [f"{MODULE_PATH}/internal/{m}{sub}" for sub in SUBPACKAGES]


def matrix_imports(rules: Rules) -> dict[str, list[str]]:
    """File path -> imports, for the throwaway module.

    Every package gets a source file that imports every other package of the
    matrix, and an external test file (package <name>_test) that also imports
    its own package, so test files are checked too.
    """
    every = [p for m in rules.modules for p in module_pkgs(m)]
    files: dict[str, list[str]] = {}
    for m in rules.modules:
        for sub in SUBPACKAGES:
            pkg = f"{MODULE_PATH}/internal/{m}{sub}"
            name = (sub or "/" + m).rsplit("/", 1)[1]
            files[f"/internal/{m}{sub}/{name}.go"] = [p for p in every if p != pkg] + [VENDOR_IMPORT]
            files[f"/internal/{m}{sub}/{name}_ext_test.go"] = every + [VENDOR_IMPORT]
    files["/cmd/gumption/main.go"] = every + [VENDOR_IMPORT]
    # Lint rules (tools/) may import only the ruleguard DSL.
    files[TOOLS_FILE] = [port_pkg(rules.modules[0]), impl_pkg(rules.modules[-1]), VENDOR_IMPORT]
    return files


def expected_violations(rules: Rules) -> set[tuple[str, str]]:
    """(file, import) pairs the design forbids in the matrix module.

    A file in internal/<m> (the port) may import its own port and the ports
    its design cell names. A file in a subpackage of internal/<m> (an
    implementation) may import any package of its own module and those ports.
    """
    out: set[tuple[str, str]] = set()
    for path, imports in matrix_imports(rules).items():
        if path.startswith("/cmd/"):
            continue
        if path == TOOLS_FILE:
            out |= {(path, imp) for imp in imports}
            continue
        parts = path.split("/")
        m = parts[2]
        allowed = {port_pkg(d) for d in rules.deps[m]} | {port_pkg(m)}
        if len(parts) > 4:
            allowed |= set(module_pkgs(m))
        for imp in imports:
            if imp == VENDOR_IMPORT:
                if m in rules.vendor_free:
                    out.add((path, imp))
            elif imp not in allowed:
                out.add((path, imp))
    return out


# The only top-level keys .go-arch-lint.yml may use. go-arch-lint also has
# exclude and excludeFiles, which take files out of the check; the matrix
# cannot see an excluded path it does not generate, so any other top-level
# key (quoted or not) is rejected here.
TOP_LEVEL_KEYS = ("version", "workdir", "allow", "vendors", "components", "deps")
TOP_LEVEL_LINE = re.compile(r"""^(?P<q>["']?)(?P<key>[A-Za-z_][\w-]*)(?P=q)\s*:""")
EXCLUDE_ANYWHERE = re.compile(r"""(?m)^\s*["']?(exclude|excludeFiles)["']?\s*:""")


def config_problems(config: str) -> list[str]:
    """Problems in the config text that the matrix cannot see."""
    problems: list[str] = []
    for n, line in enumerate(config.splitlines(), 1):
        if not line.strip() or line.lstrip().startswith("#") or line[0] in " \t":
            continue
        m = TOP_LEVEL_LINE.match(line)
        if not m or m["key"] not in TOP_LEVEL_KEYS:
            problems.append(f".go-arch-lint.yml:{n}: top-level {line.strip()!r} is not allowed "
                            f"(only {', '.join(TOP_LEVEL_KEYS)}; no exclude or excludeFiles)")
    for k in EXCLUDE_ANYWHERE.findall(config):
        problems.append(f".go-arch-lint.yml: '{k}' is not allowed: every Go file, tests included, is checked")
    return problems


UNMAPPED = ("/internal/newmodule/x.go", "/plugins/notifier/example/x.go", "/cmd/other/main.go")


def go_source(path: str, imports: list[str]) -> str:
    pkg = Path(path).parent.name
    if path.endswith("_test.go"):
        pkg += "_test"
    if path.startswith("/cmd/"):
        pkg = "main"
    lines = [f"package {pkg}", ""] + [f'import _ "{i}"' for i in imports]
    return "\n".join(lines) + "\n"


def build_tree(tmp: Path, rules: Rules) -> None:
    (tmp / "go.mod").write_text(f"module {MODULE_PATH}\n\ngo 1.27\n")
    config = (ROOT / ".go-arch-lint.yml").read_text()
    # The matrix is full of import cycles, which deep scan (type-checking)
    # cannot load. Import rules do not depend on deep scan.
    config, n = re.subn(r"(?m)^(\s*deepScan:\s*)true\s*$", r"\1false", config)
    if n != 1:
        raise ValueError(".go-arch-lint.yml: expected exactly one 'deepScan: true' under allow")
    (tmp / ".go-arch-lint.yml").write_text(config)
    shutil.copytree(ROOT / "tools", tmp / "tools")
    for path, imports in matrix_imports(rules).items():
        target = tmp / path.lstrip("/")
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(go_source(path, imports))
    for path in UNMAPPED:
        target = tmp / path.lstrip("/")
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(go_source(path, []))


def run_arch_lint(tmp: Path) -> dict:
    proc = subprocess.run(
        ["go-arch-lint", "check", "--json", "--output-color=false",
         "--max-warnings", "32768", "--project-path", str(tmp)],
        capture_output=True, text=True, check=False,
    )
    try:
        data = json.loads(proc.stdout)
    except json.JSONDecodeError as exc:
        raise RuntimeError(f"go-arch-lint gave no JSON (exit {proc.returncode}):\n"
                           f"{proc.stdout}{proc.stderr}") from exc
    if data.get("Type") != "models.Check":
        raise RuntimeError(f"go-arch-lint failed: {json.dumps(data)[:2000]}")
    return data["Payload"]


def compare(rules: Rules, payload: dict) -> list[str]:
    """Problems: differences between reported and expected violations."""
    problems: list[str] = []
    if payload.get("OmittedCount"):
        problems.append(f"go-arch-lint omitted {payload['OmittedCount']} warnings")
    for w in payload.get("ExecutionWarnings") or []:
        problems.append(f"go-arch-lint execution warning: {w}")
    got = {(w["FileRelativePath"], w["ResolvedImportName"]) for w in payload.get("ArchWarningsDeps") or []}
    want = expected_violations(rules)
    for path, imp in sorted(want - got):
        problems.append(f"too loose: {path} may import {imp}, the design forbids it")
    for path, imp in sorted(got - want):
        problems.append(f"too strict: {path} may not import {imp}, the design allows it")
    unmatched = {w.get("FileRelativePath") for w in payload.get("ArchWarningsNotMatched") or []}
    for path in UNMAPPED:
        if path not in unmatched:
            problems.append(f"not reported: {path} belongs to no component")
    for path in sorted(unmatched - set(UNMAPPED)):
        problems.append(f"unexpected: {path} reported as belonging to no component")
    return problems


def module_dirs_match(rules: Rules, root: Path) -> list[str]:
    """Problems: internal/ directories that differ from the design table."""
    internal = root / "internal"
    dirs = {p.name for p in internal.iterdir() if p.is_dir()} if internal.is_dir() else set()
    want = set(rules.modules)
    problems = [f"internal/{m}: in docs/design.md but missing" for m in sorted(want - dirs)]
    problems += [f"internal/{d}: not a module in docs/design.md" for d in sorted(dirs - want)]
    return problems


def main() -> int:
    rules = parse_design((ROOT / "docs" / "design.md").read_text())
    problems = module_dirs_match(rules, ROOT)
    problems += config_problems((ROOT / ".go-arch-lint.yml").read_text())
    with tempfile.TemporaryDirectory(prefix="arch-canaries-") as d:
        tmp = Path(d)
        build_tree(tmp, rules)
        problems += compare(rules, run_arch_lint(tmp))
    for p in problems:
        print(f"arch canaries: {p}", file=sys.stderr)
    if problems:
        print(f"arch canaries: {len(problems)} problem(s); .go-arch-lint.yml does not match "
              "docs/design.md -> Modules and boundaries", file=sys.stderr)
        return 1
    n = len(expected_violations(rules))
    print(f"arch canaries: ok ({len(rules.modules)} modules, {n} forbidden imports caught)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
