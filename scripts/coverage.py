#!/usr/bin/env python3
"""Go test coverage: per-module floors, and no drop against a base commit.

docs/design.md -> Mechanical guardrails 6: coverage floors per module, 90%
for `domain`, `query`, `alerting` and `identity`, 70% elsewhere; coverage may
not drop on a PR.

Two subcommands:

    coverage.py run --out PROFILE [--dir DIR]
        Run every Go test, the integration tests included (build tag
        `integration`; needs Docker), with -coverpkg=./... so a statement
        counts as covered when a test of any package runs it. Writes a Go
        cover profile. `just test-integration` runs this.

    coverage.py check PROFILE [--base-ref REF | --base-profile P --base-dir D]
        Fail if a module is under its floor. With a base, also fail if a
        module's coverage is lower than at the base (the total is shown,
        not compared). With
        --base-ref, the base is measured here: the commit is checked out into
        a temporary git worktree and `run` is executed there, so both sides
        are measured the same way (this script's rules and module map).

A module is `internal/<name>`, `cmd/<name>`, `plugins/<port>/<name>`, or the
first directory of any other package (`web`, `schema`). Generated files (the
"Code generated ... DO NOT EDIT." header, read as scripts/check_nolint.py
reads it) are left out: their coverage says nothing about the tests. A module
with no statements has no floor.

A drop is a module whose percentage, rounded to one decimal, is lower than at
the base. Both sides are deterministic runs of the same tests, so a drop is
code added without tests or a test that no longer runs some code. A module
that is new, or has no statements at the base, has only its floor. The total
is shown but not compared: a new module that meets its floor may still pull
the average down.

The table goes to stdout and, in GitHub Actions, to the job summary.
"""
from __future__ import annotations

import argparse
import os
import re
import subprocess
import sys
import tempfile
from dataclasses import dataclass
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from check_nolint import is_generated  # noqa: E402

ROOT = Path(__file__).resolve().parent.parent

STRICT_MODULES = frozenset(
    {"internal/domain", "internal/query", "internal/alerting", "internal/identity"}
)
STRICT_FLOOR = 90.0
DEFAULT_FLOOR = 70.0

GO_TEST = (
    "go", "test", "-tags", "integration", "-count=1",
    "-covermode=set", "-coverpkg=./...",
)
# A profile line: path/file.go:startLine.startCol,endLine.endCol numStmts count
LINE = re.compile(r"^(.+\.go):(\d+\.\d+,\d+\.\d+) (\d+) (\d+)$")


@dataclass
class Totals:
    statements: int = 0
    covered: int = 0

    @property
    def percent(self) -> float:
        return 100.0 * self.covered / self.statements if self.statements else 100.0


def floor_for(module: str) -> float:
    return STRICT_FLOOR if module in STRICT_MODULES else DEFAULT_FLOOR


def module_of(rel: str) -> str:
    """The module a file belongs to, from its path relative to the repo root."""
    parts = rel.split("/")[:-1]
    if parts[:1] in (["internal"], ["cmd"]) and len(parts) >= 2:
        return "/".join(parts[:2])
    if parts[:1] == ["plugins"] and len(parts) >= 3:
        return "/".join(parts[:3])
    return parts[0] if parts else "(root)"


def go_module_path(project: Path) -> str:
    for line in (project / "go.mod").read_text().splitlines():
        if line.startswith("module "):
            return line.split()[1]
    raise SystemExit(f"coverage: no module line in {project / 'go.mod'}")


def parse_profile(text: str) -> dict[str, int]:
    """Statements per block, merged over test binaries: covered if any ran it.

    The value is +n for a covered block of n statements and -n for an
    uncovered one, keyed by "file:range".
    """
    blocks: dict[str, int] = {}
    lines = text.split("\n")
    if not lines or not lines[0].startswith("mode: "):
        raise ValueError("not a Go cover profile (no 'mode:' line)")
    for number, line in enumerate(lines[1:], start=2):
        if not line.strip():
            continue
        match = LINE.match(line)
        if not match:
            raise ValueError(f"line {number}: cannot parse {line!r}")
        key = f"{match[1]}:{match[2]}"
        stmts, count = int(match[3]), int(match[4])
        if count > 0 or key not in blocks:
            blocks[key] = stmts if count > 0 else -stmts
    return blocks


def summarize(profile: str, project: Path) -> dict[str, Totals]:
    """Coverage per module, generated files left out."""
    prefix = go_module_path(project) + "/"
    generated: dict[str, bool] = {}
    modules: dict[str, Totals] = {}
    for key, value in parse_profile(profile).items():
        path = key.rsplit(":", 1)[0]
        if not path.startswith(prefix):
            raise ValueError(f"{path} is outside module {prefix.rstrip('/')}")
        rel = path[len(prefix):]
        if rel not in generated:
            source = project / rel
            if not source.is_file():
                raise ValueError(f"{rel} is in the profile but not in {project}")
            generated[rel] = is_generated(source.read_text(encoding="utf-8"))
        if generated[rel]:
            continue
        totals = modules.setdefault(module_of(rel), Totals())
        totals.statements += abs(value)
        totals.covered += max(value, 0)
    return modules


def total_of(modules: dict[str, Totals]) -> Totals:
    return Totals(
        sum(t.statements for t in modules.values()),
        sum(t.covered for t in modules.values()),
    )


def failures(current: dict[str, Totals], base: dict[str, Totals] | None) -> list[str]:
    found = []
    for module, totals in sorted(current.items()):
        floor = floor_for(module)
        if totals.statements and totals.percent < floor:
            found.append(f"{module}: {totals.percent:.1f}% is under its {floor:.0f}% floor")
    if base is None:
        return found
    for module, now, before in ((m, current[m], base[m]) for m in sorted(current) if m in base):
        if now.statements and before.statements and round(now.percent, 1) < round(before.percent, 1):
            found.append(
                f"{module}: {now.percent:.1f}% dropped from {before.percent:.1f}% at the base"
            )
    return found


def table(current: dict[str, Totals], base: dict[str, Totals] | None) -> str:
    rows = ["| Module | Statements | Coverage | Floor | Base |", "| --- | ---: | ---: | ---: | ---: |"]
    entries = sorted(current.items()) + [("total", total_of(current))]
    for module, totals in entries:
        if not totals.statements:
            continue
        floor = "" if module == "total" else f"{floor_for(module):.0f}%"
        before = ""
        if base is not None:
            other = total_of(base) if module == "total" else base.get(module)
            before = f"{other.percent:.1f}%" if other and other.statements else "new"
        rows.append(f"| {module} | {totals.statements} | {totals.percent:.1f}% | {floor} | {before} |")
    return "\n".join(rows)


def run(out: Path, project: Path) -> int:
    out.parent.mkdir(parents=True, exist_ok=True)
    cmd = [*GO_TEST, f"-coverprofile={out.resolve()}", "./..."]
    print("coverage:", " ".join(cmd), f"(in {project})", flush=True)
    return subprocess.run(cmd, cwd=project, check=False).returncode


def measure_ref(ref: str) -> dict[str, Totals]:
    """Check out `ref` into a temporary worktree and measure it."""
    with tempfile.TemporaryDirectory(prefix="gumption-coverage-") as tmp:
        tree = Path(tmp) / "base"
        subprocess.run(["git", "worktree", "add", "--detach", str(tree), ref], cwd=ROOT, check=True)
        try:
            profile = Path(tmp) / "base.out"
            if run(profile, tree) != 0:
                raise SystemExit(f"coverage: the tests fail at the base {ref}; cannot compare")
            return summarize(profile.read_text(encoding="utf-8"), tree)
        finally:
            subprocess.run(["git", "worktree", "remove", "--force", str(tree)], cwd=ROOT, check=False)


def check(args: argparse.Namespace) -> int:
    current = summarize(Path(args.profile).read_text(encoding="utf-8"), Path(args.dir))
    base = None
    if args.base_ref:
        base = measure_ref(args.base_ref)
    elif args.base_profile:
        base = summarize(Path(args.base_profile).read_text(encoding="utf-8"), Path(args.base_dir))
    report = table(current, base)
    found = failures(current, base)
    verdict = "\n".join(f"- {f}" for f in found) if found else "All modules meet their floors" + (
        "; none dropped against the base." if base is not None else "."
    )
    print(report, verdict, sep="\n\n")
    summary = os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        with open(summary, "a", encoding="utf-8") as handle:
            handle.write(f"## Go coverage\n\n{report}\n\n{verdict}\n")
    return 1 if found else 0


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n", 1)[0])
    sub = parser.add_subparsers(dest="command", required=True)
    run_p = sub.add_parser("run", help="run the tests and write a cover profile")
    run_p.add_argument("--out", required=True)
    run_p.add_argument("--dir", default=str(ROOT))
    check_p = sub.add_parser("check", help="enforce floors and, with a base, no drop")
    check_p.add_argument("profile")
    check_p.add_argument("--dir", default=str(ROOT), help="project the profile was measured in")
    group = check_p.add_mutually_exclusive_group()
    group.add_argument("--base-ref", help="git commit to measure and compare against")
    group.add_argument("--base-profile", help="cover profile of the base")
    check_p.add_argument("--base-dir", help="project the base profile was measured in")
    args = parser.parse_args(argv)
    if args.command == "run":
        return run(Path(args.out), Path(args.dir))
    if args.base_profile and not args.base_dir:
        parser.error("--base-profile needs --base-dir")
    try:
        return check(args)
    except ValueError as err:
        print(f"coverage: {err}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
