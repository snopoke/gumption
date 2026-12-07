#!/usr/bin/env python3
"""Prove that every rule in .golangci.yml still fires.

Covers the rules docs/design.md names (errcheck, gosec, exhaustive, naked
goroutines, size limits) plus nolintlint, gofmt, gosec's `nosec: true` and
`generated: strict`; the other bug-finding linters in the config have no
canary. It also covers files that `./...` skips (a build tag, another GOOS or
GOARCH): those are linted through scripts/lint_constraints.py, as `just lint`
does.

A lint rule that silently stops firing (a typo in the config, a renamed
setting, a linter dropped by an upgrade) looks exactly like clean code. This
script builds a throwaway Go module outside the repository, copies the real
.golangci.yml and ruleguard rules into it, adds one small file per case, and
runs golangci-lint once. Each case states the linters that must report its
file: a canary must be reported by exactly those linters, and a control (a
file just inside a limit or inside an exemption) must be reported by none.

The module also holds a decoy `.golangci.json` that enables no linter.
golangci-lint prefers it to `.golangci.yml` when it looks for a config, so the
run stops with "no linters enabled" unless the config is named with --config,
as `just lint` does too.

Run by `just lint-canaries`, which `just check` includes. Needs golangci-lint
and go on PATH (the versions pinned in mise.toml). Nothing is written to the
working tree.
"""

from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys
import tempfile
from dataclasses import dataclass
from pathlib import Path

import lint_constraints

ROOT = Path(__file__).resolve().parent.parent
# Files the temporary module needs so that the real config loads unchanged.
COPIED = [".golangci.yml", "go.mod", "go.sum", "tools/ruleguard/rules.go"]


@dataclass(frozen=True)
class Case:
    """One file in the temporary module and the linters that must report it."""

    name: str
    path: str
    source: str
    want: frozenset[str]


def func_with_body_lines(name: str, lines: int) -> str:
    """A function with `lines` lines between its `func` line and closing brace."""
    body = "\tx := 0\n" + "\tx++\n" * (lines - 2) + "\treturn x\n"
    return f"// {name} is a canary.\nfunc {name}() int {{\n{body}}}\n"


def file_with_lines(package: str, lines: int) -> str:
    """A gofmt-clean file with exactly `lines` lines."""
    head = f"// Package {package} is a canary.\npackage {package}\n\n// Canary values.\nvar (\n"
    tail = ")\n"
    count = lines - head.count("\n") - tail.count("\n")
    # Fixed-width names, so gofmt has nothing to align.
    out = head + "".join(f"\tV{i:04d} = 0\n" for i in range(count)) + tail
    assert out.count("\n") == lines, (out.count("\n"), lines)
    return out


def unchecked_remove(package: str, header: str = "") -> str:
    """A file that drops the error of os.Remove (errcheck and gosec G104)."""
    return (f'{header}package {package}\n\nimport "os"\n\n// F is a canary.\n'
            'func F() {\n\tos.Remove("x")\n}\n')


def func_literal_with_body_lines(name: str, lines: int) -> str:
    """A package-level function literal whose body has `lines` lines."""
    body = "\tx := 0\n" + "\tx++\n" * (lines - 2) + "\treturn x\n"
    return f"// {name} is a canary.\nvar {name} = func() int {{\n{body}}}\n"


# Found by golangci-lint before .golangci.yml when no --config is given.
DECOY_CONFIG = '{"version": "2", "linters": {"default": "none"}}\n'

GOROUTINE = """package {package}

func work() {{}}

// Start is a canary.
func Start() {{
	go work()
	go func() {{}}()
}}
"""

CASES = [
    Case(
        "errcheck: unchecked error",
        "internal/canaryerrcheck/a.go",
        'package canaryerrcheck\n\nimport "os"\n\n// F is a canary.\n'
        'func F() {\n\tos.Remove("x")\n}\n',
        frozenset({"errcheck", "gosec"}),  # gosec G104 sees it too
    ),
    Case(
        "errcheck: error discarded with blank",
        "internal/canaryerrblank/a.go",
        'package canaryerrblank\n\nimport "os"\n\n// F is a canary.\n'
        'func F() {\n\t_ = os.Remove("x")\n}\n',
        frozenset({"errcheck"}),
    ),
    Case(
        "gosec: weak hash",
        "internal/canarygosec/a.go",
        'package canarygosec\n\nimport "crypto/md5"\n\n// F is a canary.\n'
        "func F(b []byte) [16]byte {\n\treturn md5.Sum(b)\n}\n",
        frozenset({"gosec"}),
    ),
    Case(
        "exhaustive: switch misses an enum member",
        "internal/canaryexhaustive/a.go",
        "package canaryexhaustive\n\n// State is a canary enum.\ntype State int\n\n"
        "// States.\nconst (\n\tQueued State = iota\n\tRunning\n\tDone\n)\n\n"
        "// F is a canary.\nfunc F(s State) string {\n\tswitch s {\n"
        '\tcase Queued:\n\t\treturn "queued"\n\tcase Running:\n\t\treturn "running"\n'
        '\tdefault:\n\t\treturn "?"\n\t}\n}\n',
        frozenset({"exhaustive"}),
    ),
    Case(
        "naked goroutine outside internal/platform",
        "internal/canarygoroutine/a.go",
        GOROUTINE.format(package="canarygoroutine"),
        frozenset({"gocritic"}),
    ),
    Case(
        "naked goroutine with call arguments",
        "internal/canarygoroutineargs/a.go",
        "package canarygoroutineargs\n\nfunc work(int) {}\n\n// Start is a canary.\n"
        "func Start() {\n\tgo work(1)\n}\n",
        frozenset({"gocritic"}),
    ),
    Case(
        "control: goroutine inside internal/platform",
        "internal/platform/a.go",
        GOROUTINE.format(package="platform"),
        frozenset(),
    ),
    Case(
        "naked goroutine in a sibling of internal/platform",
        "internal/platformx/a.go",
        GOROUTINE.format(package="platformx"),
        frozenset({"gocritic"}),
    ),
    Case(
        "naked goroutine in another tree's internal/platform",
        "plugins/canary/internal/platform/a.go",
        GOROUTINE.format(package="platform"),
        frozenset({"gocritic"}),
    ),
    Case(
        "errcheck applies to test files",
        "internal/canaryerrcheck/a_test.go",
        'package canaryerrcheck\n\nimport (\n\t"os"\n\t"testing"\n)\n\n'
        'func TestRemove(t *testing.T) {\n\t_ = os.Remove(t.Name())\n}\n',
        frozenset({"errcheck"}),
    ),
    Case(
        "control: goroutine in a test file",
        "internal/canarygoroutine/a_test.go",
        'package canarygoroutine\n\nimport "testing"\n\n'
        "func TestStart(t *testing.T) {\n\tdone := make(chan struct{})\n"
        "\tgo func() { close(done) }()\n\t<-done\n}\n",
        frozenset(),
    ),
    Case(
        "funlen: function with an 81-line body",
        "internal/canaryfunlen81/a.go",
        "package canaryfunlen81\n\n" + func_with_body_lines("F", 81),
        frozenset({"funlen"}),
    ),
    Case(
        "control: function with an 80-line body",
        "internal/canaryfunlen80/a.go",
        "package canaryfunlen80\n\n" + func_with_body_lines("F", 80),
        frozenset(),
    ),
    Case(
        "funlen applies to cmd/: main with an 81-line body",
        "cmd/canarycmd/main.go",
        "package main\n\nfunc main() {\n\tx := 0\n" + "\tx++\n" * 79 + "\t_ = x\n}\n",
        frozenset({"funlen"}),
    ),
    Case(
        "funlen applies to test files: test with an 81-line body",
        "internal/canaryfunlen80/a_test.go",
        'package canaryfunlen80\n\nimport "testing"\n\nfunc TestLong(t *testing.T) {\n'
        + "\tt.Helper()\n" * 81 + "}\n",
        frozenset({"funlen"}),
    ),
    Case(
        "function literal with an 81-line body",
        "internal/canaryfunclit81/a.go",
        "package canaryfunclit81\n\n" + func_literal_with_body_lines("F", 81),
        frozenset({"gocritic"}),
    ),
    Case(
        "control: function literal with an 80-line body",
        "internal/canaryfunclit80/a.go",
        "package canaryfunclit80\n\n" + func_literal_with_body_lines("F", 80),
        frozenset(),
    ),
    Case(
        "file length: 501 lines",
        "internal/canaryfile501/a.go",
        file_with_lines("canaryfile501", 501),
        frozenset({"revive"}),
    ),
    Case(
        "control: file with 500 lines",
        "internal/canaryfile500/a.go",
        file_with_lines("canaryfile500", 500),
        frozenset(),
    ),
    Case(
        "file length applies to test files: 501 lines",
        "internal/canarytestfile501/a_test.go",
        file_with_lines("canarytestfile501", 501),
        frozenset({"revive"}),
    ),
    Case(
        "gosec ignores #nosec (nosec: true)",
        "internal/canarynosec/a.go",
        'package canarynosec\n\nimport "os"\n\n// F is a canary.\n'
        "func F(p string) ([]byte, error) {\n\treturn os.ReadFile(p) // #nosec G304 -- canary\n}\n",
        frozenset({"gosec"}),
    ),
    Case(
        "gosec ignores //gosec:disable (nosec: true)",
        "internal/canarygosecdisable/a.go",
        'package canarygosecdisable\n\nimport "os"\n\n// F is a canary.\n'
        "func F(p string) ([]byte, error) {\n"
        "\t//gosec:disable G304 -- canary\n\treturn os.ReadFile(p)\n}\n",
        frozenset({"gosec"}),
    ),
    Case(
        "generated: strict, a loose header does not exempt a file",
        "internal/canarylooseheader/a.go",
        "// Code generated by hand; do not edit.\n\npackage canarylooseheader\n\n"
        + func_with_body_lines("F", 81),
        frozenset({"funlen"}),
    ),
    Case(
        "control: the standard generated header exempts a file",
        "internal/canarygenerated/a.go",
        "// Code generated by canary. DO NOT EDIT.\n\npackage canarygenerated\n\n"
        + func_with_body_lines("F", 81),
        frozenset(),
    ),
    Case(
        "nolintlint: suppression without a linter name",
        "internal/canarynolint/a.go",
        'package canarynolint\n\nimport "os"\n\n// F is a canary.\n'
        'func F() {\n\tos.Remove("x") //nolint // reason\n}\n',
        frozenset({"nolintlint"}),
    ),
    Case(
        "nolintlint: suppression without a reason",
        "internal/canarynolintreason/a.go",
        'package canarynolintreason\n\nimport "os"\n\n// F is a canary.\n'
        'func F() {\n\t_ = os.Remove("x") //nolint:errcheck\n}\n',
        frozenset({"nolintlint"}),
    ),
    Case(
        "gofmt: unformatted file",
        "internal/canarygofmt/a.go",
        "package canarygofmt\n\n// F is a canary.\nfunc F() int {\n        return 1\n}\n",
        frozenset({"gofmt", "goimports"}),
    ),
    # Files `./...` does not load; scripts/lint_constraints.py lints them.
    Case(
        "build tag: 81-line function behind //go:build prod",
        "internal/canarytagfunlen/a.go",
        "//go:build prod\n\npackage canarytagfunlen\n\n" + func_with_body_lines("F", 81),
        frozenset({"funlen"}),
    ),
    Case(
        "control: 80-line function behind //go:build prod",
        "internal/canarytagcontrol/a.go",
        "//go:build prod\n\npackage canarytagcontrol\n\n" + func_with_body_lines("F", 80),
        frozenset(),
    ),
    Case(
        "build tag in a package whose other files build by default",
        "internal/canarymixed/b.go",
        "//go:build prod\n\npackage canarymixed\n\n" + func_with_body_lines("G", 81),
        frozenset({"funlen"}),
    ),
    Case(
        "control: the untagged file next to it",
        "internal/canarymixed/a.go",
        "package canarymixed\n\n" + func_with_body_lines("F", 80),
        frozenset(),
    ),
    Case(
        "other GOOS: unchecked error in a _windows.go file",
        "internal/canarywindows/a_windows.go",
        unchecked_remove("canarywindows"),
        frozenset({"errcheck", "gosec"}),
    ),
    Case(
        "other GOOS and GOARCH: unchecked error in a _darwin_arm64.go file",
        "internal/canarydarwin/a_darwin_arm64.go",
        unchecked_remove("canarydarwin"),
        frozenset({"errcheck", "gosec"}),
    ),
    Case(
        "negated GOOS: unchecked error behind //go:build !linux && !darwin",
        "internal/canarynotlinux/a.go",
        unchecked_remove("canarynotlinux", "//go:build !linux && !darwin\n\n"),
        frozenset({"errcheck", "gosec"}),
    ),
    Case(
        "tag and GOOS on a test file: //go:build windows && integration",
        "internal/canarywindowsint/a_test.go",
        "//go:build windows && integration\n\n"
        'package canarywindowsint\n\nimport (\n\t"os"\n\t"testing"\n)\n\n'
        'func TestRemove(t *testing.T) {\n\t_ = os.Remove(t.Name())\n}\n',
        frozenset({"errcheck"}),
    ),
]


def run_lint(module: Path) -> dict[str, set[str]]:
    """Run golangci-lint in `module`; return {relative file: {linter, ...}}."""
    proc = subprocess.run(
        ["golangci-lint", "run", "--config", ".golangci.yml", "--output.json.path=stdout",
         "--output.text.path=stderr", "./..."],
        cwd=module, capture_output=True, text=True, check=False,
        # A cold cache every run: golangci-lint's cache does not notice a
        # change to the ruleguard rules file, so a warm one can report "ok"
        # for a rule that no longer fires.
        env={**os.environ, "GOLANGCI_LINT_CACHE": str(module / ".lint-cache")},
    )
    # The canaries must make lint exit 1 ("issues found"), the code `just lint`
    # relies on. 0 means findings no longer fail the run; anything else means
    # lint did not run.
    if proc.returncode != 1:
        raise RuntimeError(f"golangci-lint exited {proc.returncode}, want 1:\n{proc.stderr}")
    if "level=warning" in proc.stderr or "level=error" in proc.stderr:
        raise RuntimeError(f"golangci-lint reported a problem:\n{proc.stderr}")
    found: dict[str, set[str]] = {}
    # The JSON report is the first value on stdout; a text summary may follow.
    report, _ = json.JSONDecoder().raw_decode(proc.stdout)
    for issue in report.get("Issues") or []:
        found.setdefault(issue["Pos"]["Filename"], set()).add(issue["FromLinter"])
    return found


def run_constrained(module: Path) -> dict[str, set[str]]:
    """Lint the files `./...` skips, as `just lint` does; same result shape."""
    files = sorted(p.relative_to(module).as_posix() for p in module.rglob("*.go")
                   if ".lint-cache" not in p.parts)
    plan, exempt = lint_constraints.build_plan(module, files)
    if plan.unlintable:
        raise RuntimeError(f"lint_constraints cannot lint: {plan.unlintable}")
    if exempt != {"tools/ruleguard/rules.go"}:
        raise RuntimeError(f"want only the ruleguard rules exempt, got {sorted(exempt)}")
    found: dict[str, set[str]] = {}
    for config, paths in sorted(plan.configs.items()):
        cmd = lint_constraints.lint_command(
            config, paths, ["--output.json.path=stdout", "--output.text.path=stderr"])
        proc = lint_constraints.run(cmd, module, {
            **config.env(), "GOLANGCI_LINT_CACHE": str(module / ".lint-cache")})
        if proc.returncode not in (0, 1):
            raise RuntimeError(f"golangci-lint ({config.describe()}) exited "
                               f"{proc.returncode}:\n{proc.stderr}")
        if "level=warning" in proc.stderr or "level=error" in proc.stderr:
            raise RuntimeError(f"golangci-lint ({config.describe()}) reported a problem:\n{proc.stderr}")
        report, _ = json.JSONDecoder().raw_decode(proc.stdout)
        for issue in report.get("Issues") or []:
            found.setdefault(issue["Pos"]["Filename"], set()).add(issue["FromLinter"])
    return found


def check(cases: list[Case], found: dict[str, set[str]]) -> list[str]:
    """Compare what lint reported with what each case wants; return failures."""
    failures = []
    known = {c.path for c in cases}
    for case in cases:
        got = found.get(case.path, set())
        if got != case.want:
            failures.append(
                f"{case.name} ({case.path}): want {sorted(case.want) or 'no issues'}, "
                f"got {sorted(got) or 'no issues'}"
            )
    for path in sorted(set(found) - known):
        failures.append(f"unexpected issues in {path}: {sorted(found[path])}")
    return failures


def main() -> int:
    with tempfile.TemporaryDirectory(prefix="gumption-lint-canaries-") as tmp:
        module = Path(tmp)
        for rel in COPIED:
            (module / rel).parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / rel, module / rel)
        (module / ".golangci.json").write_text(DECOY_CONFIG)
        for case in CASES:
            target = module / case.path
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(case.source)
        try:
            found = run_lint(module)
            for path, linters in run_constrained(module).items():
                found.setdefault(path, set()).update(linters)
        except RuntimeError as err:
            print(f"lint canaries: {err}", file=sys.stderr)
            return 2
    failures = check(CASES, found)
    for failure in failures:
        print(f"lint canaries: FAIL {failure}", file=sys.stderr)
    if failures:
        return 1
    print(f"lint canaries: ok ({len(CASES)} cases)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
