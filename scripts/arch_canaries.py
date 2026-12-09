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

Last, it runs `just arch`'s script (scripts/arch.py) on copies of the project
with a package whose files are all behind build constraints added
(CONSTRAINT_CASES): such a package must be checked, deep scan included, under
a configuration that loads it, not abort the run or slip past it.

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

# Rows of the table that are not Go modules under internal/. The `web` row is
# the SPA; its one Go package, web/ (embeds and serves the build), is
# checked with WEB_PKG below.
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
            named = tuple(re.findall(r"`([a-z]+)`", may))
            unknown = [n for n in named if n not in names or n in API_SERVICE_PORTS]
            if unknown:
                raise ValueError(f"docs/design.md: api: cannot read 'May import' cell {may!r}")
            deps[name] = named + API_SERVICE_PORTS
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

# web/ (component `web`) may import only the standard library and itself;
# only cmd/ may import it.
WEB_PKG = f"{MODULE_PATH}/web"
WEB_FILE = "/web/web.go"
WEB_TEST_FILE = "/web/web_ext_test.go"

# schema/ (component `schema`) embeds the SQL migrations. Like web/, it may
# import only the standard library and itself, and only cmd/ may import it:
# cmd/ hands each store module its migrations as an fs.FS.
SCHEMA_PKG = f"{MODULE_PATH}/schema"
SCHEMA_FILE = "/schema/schema.go"
SCHEMA_TEST_FILE = "/schema/schema_ext_test.go"

# Root packages outside internal/ that only cmd/ may import: file, external
# test file, and the package itself.
LEAF_PKGS = ((WEB_FILE, WEB_TEST_FILE, WEB_PKG), (SCHEMA_FILE, SCHEMA_TEST_FILE, SCHEMA_PKG))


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
            files[f"/internal/{m}{sub}/{name}.go"] = [p for p in every if p != pkg] + [WEB_PKG, SCHEMA_PKG, VENDOR_IMPORT]
            files[f"/internal/{m}{sub}/{name}_ext_test.go"] = every + [WEB_PKG, SCHEMA_PKG, VENDOR_IMPORT]
    files["/cmd/gumption/main.go"] = every + [WEB_PKG, SCHEMA_PKG, VENDOR_IMPORT]
    for file, test_file, pkg in LEAF_PKGS:
        others = [p for _, _, p in LEAF_PKGS if p != pkg]
        files[file] = every + others + [VENDOR_IMPORT]
        files[test_file] = every + others + [pkg, VENDOR_IMPORT]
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
        leaf = next((pkg for file, test_file, pkg in LEAF_PKGS if path in (file, test_file)), None)
        if leaf:
            out |= {(path, imp) for imp in imports if imp != leaf}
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


UNMAPPED = ("/internal/newmodule/x.go", "/plugins/notifier/example/x.go", "/cmd/other/main.go",
            "/web/zzsub/x.go", "/schema/zzsub/x.go")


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


# Packages whose files are all behind build constraints, added to a copy of
# the project and checked with scripts/arch.py (`just arch`). Each case: a
# name, {path: source}, the exit status wanted, and regexes its output must match.
# `internal/platform` may import nothing but itself (stdlib only), so an
# import of `internal/domain` there is forbidden. In the deep-scan case the
# notify implementation (which may not depend on query) receives a query type
# through an interface; only deep scan sees that, and only when it loads the
# `prod` files. The two npm cases: Go files under node_modules are not the
# project's and are left out, but no project file may import them.
CANARY_PKG = "internal/platform/zzcanary"
CONSTRAINT_CASES: tuple[tuple[str, dict[str, str], int, tuple[str, ...]], ...] = (
    ("tag only, allowed imports",
     {f"{CANARY_PKG}/c.go": '//go:build prod\n\npackage zzcanary\n\nimport "strings"\n\n'
                            'var _ = strings.ToUpper\n'},
     0, ("tags=prod", r"stubbed \(no file loads\): (\S+, )*" + re.escape(CANARY_PKG) + r"\b")),
    ("GOOS only, allowed imports",
     {f"{CANARY_PKG}/c_windows.go": 'package zzcanary\n\nimport "strings"\n\nvar _ = strings.ToUpper\n'},
     # The windows run loads the canary package itself: it is not in that
     # run's stub list (other packages may be).
     0, (r"run under GOOS=windows GOARCH=\S+ CGO_ENABLED=\d tags=none"
         r"(; stubbed \(no file loads\): (?![^\n]*\bzzcanary\b)[^\n]*)?\n",)),
    ("tag and negated tag, allowed imports",
     {f"{CANARY_PKG}/c.go": '//go:build prod\n\npackage zzcanary\n',
      f"{CANARY_PKG}b/c.go": '//go:build !prod\n\npackage zzcanaryb\n'},
     # Under tags=prod the !prod package loads no file and needs its own stub.
     0, (r"tags=prod; stubbed \(no file loads\): (\S+, )*" + re.escape(CANARY_PKG + "b") + r"\b",)),
    ("tag only, forbidden import",
     {f"{CANARY_PKG}/c.go": f'//go:build prod\n\npackage zzcanary\n\nimport "{MODULE_PATH}/internal/domain"\n\n'
                            'var _ = domain.Validate\n'},
     1, (re.escape(f"shouldn't depend on {MODULE_PATH}/internal/domain in ") + r"\S*"
         + re.escape(f"/{CANARY_PKG}/c.go:5"),)),
    ("tag only, forbidden injection (deep scan)",
     {"internal/notify/zzcanary/c.go": '//go:build prod\n\npackage zzcanary\n\nimport "fmt"\n\n'
                                       '// Send is a deep-scan gate.\n'
                                       'func Send(s fmt.Stringer) string { return s.String() }\n',
      "internal/query/zzcanary/c.go": 'package zzcanary\n\n// Thing is injected.\ntype Thing struct{}\n\n'
                                      'func (Thing) String() string { return "" }\n',
      "cmd/gumption/zzcanary_prod.go": f'//go:build prod\n\npackage main\n\nimport (\n'
                                       f'\tnotify "{MODULE_PATH}/internal/notify/zzcanary"\n'
                                       f'\tquery "{MODULE_PATH}/internal/query/zzcanary"\n)\n\n'
                                       'var _ = notify.Send(query.Thing{})\n'},
     1, (re.escape("query-impl -\\-> notify-impl not allowed"),
         re.escape("go-arch-lint failed (exit 1) under GOOS=") + r"\S+ GOARCH=\S+ CGO_ENABLED=\d tags=prod")),
    ("Go file in an npm package",
     {"web/node_modules/zzpkg/golang/z.go": 'package golang\n\nimport "strings"\n\nvar _ = strings.ToUpper\n'},
     0, (r"arch: ok",)),
    ("project file imports an npm package's Go code",
     {"web/node_modules/zzpkg/golang/z.go": "package golang\n\n// X is imported.\nconst X = 1\n",
      "cmd/gumption/zzcanary_npm.go": f'package main\n\nimport "{MODULE_PATH}/web/node_modules/zzpkg/golang"\n\n'
                                      'var _ = golang.X\n'},
     1, (re.escape(f"Component cmd shouldn't depend on {MODULE_PATH}/web/node_modules/zzpkg/golang in "),)),
    ("no configuration loads it",
     {f"{CANARY_PKG}/c.go": "//go:build linux && windows\n\npackage zzcanary\n"},
     1, (re.escape(f"cannot deep-scan {CANARY_PKG}/c.go"),)),
)


# Added to every case: an unrelated tag-only package, so each case also runs
# on a tree where other packages need stubs (as the project may hold).
BYSTANDER = {"internal/platform/zzbystander/c.go": "//go:build prod\n\npackage zzbystander\n"}


def copy_with(tmp: Path, files: dict[str, str]) -> None:
    shutil.copytree(ROOT, tmp, symlinks=True, dirs_exist_ok=True,
                    ignore=shutil.ignore_patterns(".git", "node_modules"))
    for path, source in files.items():
        target = tmp / path
        if target.exists():
            raise RuntimeError(f"{path}: exists in the project; rename the canary")
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(source)


def constraint_problems() -> list[str]:
    """Problems: scripts/arch.py mishandles a package behind build constraints."""
    problems: list[str] = []
    for name, files, want_status, want_text in CONSTRAINT_CASES:
        with tempfile.TemporaryDirectory(prefix="arch-constraints-") as d:
            tmp = Path(d)
            copy_with(tmp, {**BYSTANDER, **files})
            proc = subprocess.run(
                [sys.executable, str(ROOT / "scripts" / "arch.py"), "--project-path", str(tmp)],
                cwd=tmp, capture_output=True, text=True, check=False)
            if name == CONSTRAINT_CASES[0][0]:
                # Control: plain go-arch-lint still aborts on this tree, so the
                # case tests what scripts/arch.py adds.
                plain = subprocess.run(["go-arch-lint", "check", "--output-color=false",
                                        "--project-path", str(tmp)],
                                       cwd=tmp, capture_output=True, text=True, check=False)
                if "deep scan requires fully type-checked code" not in plain.stdout + plain.stderr:
                    problems.append("control: plain go-arch-lint no longer aborts on a tag-only "
                                    "package; recheck whether scripts/arch.py is still needed")
        out = proc.stdout + proc.stderr
        if "gumption-arch-" in out:
            problems.append(f"constraints canary {name!r}: output names the temporary copy, "
                            f"not the project:\n{out}")
        if proc.returncode != want_status:
            problems.append(f"constraints canary {name!r}: exit {proc.returncode}, want {want_status}:\n{out}")
            continue
        for pattern in want_text:
            if not re.search(pattern, out):
                problems.append(f"constraints canary {name!r}: output does not match {pattern!r}:\n{out}")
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
    problems += constraint_problems()
    for p in problems:
        print(f"arch canaries: {p}", file=sys.stderr)
    if problems:
        print(f"arch canaries: {len(problems)} problem(s): .go-arch-lint.yml does not match "
              "docs/design.md -> Modules and boundaries, or scripts/arch.py mishandles a "
              "package behind build constraints", file=sys.stderr)
        return 1
    n = len(expected_violations(rules))
    print(f"arch canaries: ok ({len(rules.modules)} modules, {n} forbidden imports caught, "
          f"{len(CONSTRAINT_CASES)} build-constraint cases)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
