#!/usr/bin/env python3
"""M0 exit gate: prove every guardrail fails the gate that runs it.

The rule-level canaries (`just lint-canaries`, `arch-canaries`,
`contract-canaries`, `web-lint-canaries`, `secrets`) prove that each *rule*
still fires on a throwaway file. This script proves the end-to-end path: a
violation committed to a copy of this project makes the real gate command
fail, at the recipe that owns the guardrail and with that guardrail's
message. A rule that fires but is no longer wired into `just check` (a recipe
dropped from its dependency list, a lint run on the wrong directory) passes
the rule canaries and fails here.

For each canary the project is cloned into a temporary directory (a
`git clone --shared` of HEAD, then the working tree as it is on disk, the
uncommitted edits committed on top as "working tree"; the project itself is
never modified). The canary changes files, commits them, and runs its gate:

- `just check` for what `just check` runs (lint, size limits, import rules,
  generated code, tests, web lint and types);
- `just contracts <base>` for the contract checks (oasdiff and docs drift),
  with the commit before the canary's change as the base, as CI does;
- `just test-integration && just coverage [<base>]` for the coverage floors
  and, with the base, "coverage may not drop" (needs Docker, as CI's
  `integration` job does);
- `just secrets` for gitleaks (needs the real history: .gitleaksignore pins
  findings by commit).

A canary passes when its gate exits non-zero, the failing recipe is the
expected one (just's "Recipe `NAME` failed" line), and the output matches
the expected message. Every gate also runs once on the unmodified clone (the
control) and must pass, so a canary fails for its change, not for the tree;
and no canary's message may already match its gate's clean output, so a
message proves the guardrail fired.

Run by `just canaries` (not part of `just check`: it runs `just check` once
per canary). `--only` selects canaries, `--list` lists them, `--report`
writes a Markdown table of the run. Results of the M0 gate run are recorded
in docs/evidence/m0-012/.
"""
from __future__ import annotations

import argparse
import re
import shutil
import subprocess
import sys
import tempfile
import time
from collections.abc import Callable
from dataclasses import dataclass, field
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from gen_check import LINKED_DIRS, project_files  # noqa: E402

ROOT = Path(__file__).resolve().parent.parent
GIT_ID = ("-c", "user.name=canary", "-c", "user.email=canary@example.invalid")
MODULE = "github.com/snopoke/gumption"

# Gate name -> shell command run in the clone. {base} is the commit before
# the canary's change.
GATES = {
    "check": "just check",
    "contracts": "just contracts {base}",
    "coverage": "just test-integration && just coverage",
    "coverage-base": "just test-integration && just coverage {base}",
    "secrets": "just secrets",
}

Mutation = Callable[[Path], None]


@dataclass(frozen=True)
class Canary:
    name: str
    guardrail: str  # docs/design.md -> Mechanical guardrails
    gate: str  # key of GATES
    recipe: str  # the just recipe that must fail
    message: str  # regex the gate's output must match
    mutate: Mutation
    setup: Mutation | None = None  # committed first; part of the base
    regenerate: bool = False  # run `just gen` after mutate (contract first)


# --- mutations -------------------------------------------------------------


def write(rel: str, text: str) -> Mutation:
    def mutate(root: Path) -> None:
        path = root / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)

    return mutate


def edit(rel: str, old: str, new: str) -> Mutation:
    def mutate(root: Path) -> None:
        path = root / rel
        text = path.read_text()
        if old not in text:
            raise CanaryError(f"{rel}: {old!r} not found; update the canary")
        path.write_text(text.replace(old, new, 1))

    return mutate


def append_to_first(directory: str, suffix: str, text: str) -> Mutation:
    def mutate(root: Path) -> None:
        files = sorted((root / directory).glob(f"*{suffix}"))
        if not files:
            raise CanaryError(f"{directory}: no *{suffix} file; update the canary")
        with files[0].open("a") as f:
            f.write(text)

    return mutate


def both(*mutations: Mutation) -> Mutation:
    def mutate(root: Path) -> None:
        for m in mutations:
            m(root)

    return mutate


def go_file(package: str, body: str, imports: tuple[str, ...] = ()) -> str:
    head = f"package {package}\n\n"
    if imports:
        head += "import (\n" + "".join(f'\t"{i}"\n' for i in imports) + ")\n\n"
    return head + body


def go_long_file(lines: int) -> str:
    """A gofmt-clean Go file of exactly `lines` lines."""
    head = "package domain\n\n"
    consts = "".join(f"const zzCanary{i} = {i}\n" for i in range(lines - 2))
    return head + consts


def go_long_func(body_lines: int) -> str:
    """A gofmt-clean function whose body is `body_lines` long.

    funlen counts the lines between the braces (scripts/lint_canaries.py
    proves 80 pass and 81 fail).
    """
    body = "".join("\tn++\n" for _ in range(body_lines - 2))
    return ("// ZzCanaryLong is a canary.\nfunc ZzCanaryLong() int {\n\tn := 0\n"
            + body + "\treturn n\n}\n")


def go_untested(statements: int) -> str:
    """Exported functions no test calls: coverage of the package drops."""
    funcs = []
    for i in range(0, statements, 40):
        body = "".join(f"\tn += {j}\n" for j in range(i, min(i + 40, statements)))
        funcs.append(f"// ZzCanaryUntested{i} is never tested.\nfunc ZzCanaryUntested{i}(n int) int {{\n{body}\treturn n\n}}\n")
    return "package domain\n\n" + "\n".join(funcs)


def fake_github_token() -> str:
    # Same shape secrets_canary.py generates; random so nothing secret-looking
    # is ever committed here.
    import secrets as _secrets
    import string

    alphabet = string.ascii_letters + string.digits
    return "ghp_" + "".join(_secrets.choice(alphabet) for _ in range(36))


def secret_file(root: Path) -> None:
    (root / "zz_canary_config.py").write_text(f'GITHUB_TOKEN = "{fake_github_token()}"\n')


# A versioned endpoint for the oasdiff canary's base (the spec has none yet),
# with its docs page so the base itself is clean.
CANARY_ENDPOINT = """\
  /api/v1/zz-canaries:
    get:
      operationId: listZzCanaries
      x-permission: public
      security: []
      responses:
        "200":
          description: Canaries.
"""


def add_endpoint(root: Path) -> None:
    edit("api/openapi.yaml", "\npaths:\n", "\npaths:\n" + CANARY_ENDPOINT)(root)
    with (root / "docs/api/conventions.md").open("a") as f:
        f.write("\n<!-- canary: /api/v1/zz-canaries -->\n")


def remove_endpoint(root: Path) -> None:
    edit("api/openapi.yaml", CANARY_ENDPOINT, "")(root)
    with (root / "docs/api/conventions.md").open("a") as f:
        f.write("\n<!-- canary: endpoint removed -->\n")


CANARIES = (
    Canary("go-lint", "2 types and lint", "check", "lint", r"errcheck",
           write("internal/domain/zz_canary.go",
                 go_file("domain", 'func zzCanary() {\n\tos.Remove("x")\n}\n', ("os",)))),
    Canary("go-file-size", "9 size limits", "check", "lint", r"file-length-limit",
           write("internal/domain/zz_canary.go", go_long_file(501))),
    Canary("go-func-size", "9 size limits", "check", "lint", r"funlen",
           write("internal/domain/zz_canary.go", go_file("domain", go_long_func(81)))),
    Canary("gofmt", "2 types and lint", "check", "fmt-check", r"gofmt needed",
           write("internal/domain/zz_canary.go", "package domain\n\nfunc  zzCanary() {}\n")),
    Canary("go-import-rule", "1 boundaries", "check", "arch", r"shouldn't depend on \S*/internal/metastore",
           write("internal/query/zz_canary.go",
                 "package query\n\nimport _ \"" + MODULE + "/internal/metastore\"\n")),
    Canary("generated-drift", "3 generated code", "check", "gen-check", r"stale: internal/api/gen/",
           append_to_first("internal/api/gen", ".go", "\n// hand edit\n")),
    Canary("permission-test", "8 security", "check", "test", r"TestEveryOperationDeclaresPermission",
           edit("api/openapi.yaml", "      x-permission: public\n", ""), regenerate=True),
    Canary("web-lint", "2 types and lint", "check", "web-lint", r"no-explicit-any",
           write("web/src/features/zzcanary/a.ts", "export const x: any = 1;\n")),
    Canary("web-types", "2 types and lint", "check", "web-typecheck", r"TS2532|TS18048",
           write("web/src/features/zzcanary/a.ts",
                 "export function f(a: number[]): number {\n  return a[0] + 1;\n}\n")),
    Canary("web-file-size", "9 size limits", "check", "web-lint", r"max-lines(?!-per-function)",
           write("web/src/features/zzcanary/a.ts",
                 "".join(f"export const v{i} = {i};\n" for i in range(501)))),
    Canary("web-func-size", "9 size limits", "check", "web-lint", r"max-lines-per-function",
           write("web/src/features/zzcanary/a.ts",
                 "export function f(): number {\n  let n = 0;\n" + "  n += 1;\n" * 77
                 + "  return n;\n}\n")),
    Canary("web-import-rule", "1 boundaries", "check", "web-lint", r"no-cross-feature",
           write("web/src/features/zzcanary/a.ts",
                 'export { ServerStatus } from "../health/ServerStatus";\n')),
    Canary("docs-drift", "10 docs drift", "contracts", "docs-drift", r"api/openapi\.yaml \(API contract\) changed, but docs/api/\* did not",
           edit("api/openapi.yaml", "\npaths:\n", "\n# canary: an undocumented contract change\npaths:\n")),
    Canary("oasdiff", "4 contract compatibility", "contracts", "api-breaking", r"api-path-removed-without-deprecation[^\n]*\n\s*in API GET /api/v1/zz-canaries",
           remove_endpoint, setup=add_endpoint),
    Canary("coverage-floor", "6 coverage floors", "coverage", "coverage", r"internal/domain: [0-9.]+% is under its 90% floor",
           write("internal/domain/zz_canary.go", go_untested(2000))),
    Canary("coverage-drop", "6 coverage floors", "coverage-base", "coverage",
           r"internal/api: [0-9.]+% dropped from [0-9.]+% at the base",
           write("internal/api/server/zz_canary.go",
                 "package server\n\n// ZzCanary is never tested.\nfunc ZzCanary(n int) int {\n"
                 "\tn++\n\tn *= 2\n\tn--\n\treturn n\n}\n")),
    Canary("secrets", "8 security", "secrets", "secrets", r"leaks found: [1-9]", secret_file),
)


# --- running ---------------------------------------------------------------


class CanaryError(Exception):
    pass


@dataclass
class Result:
    name: str
    gate: str
    ok: bool
    detail: str
    seconds: float
    output: str = field(default="", repr=False)


def run(cmd: list[str] | str, cwd: Path, check: bool = True) -> subprocess.CompletedProcess[str]:
    result = subprocess.run(
        cmd, cwd=cwd, shell=isinstance(cmd, str), executable="/bin/bash" if isinstance(cmd, str) else None,
        capture_output=True, text=True, check=False,
    )
    if check and result.returncode != 0:
        raise CanaryError(f"{cmd!r} exited {result.returncode}:\n{result.stdout}{result.stderr}")
    return result


def commit(repo: Path, message: str) -> str:
    run(["git", *GIT_ID, "add", "-A"], repo)
    if run(["git", "status", "--porcelain"], repo).stdout.strip():
        run(["git", *GIT_ID, "commit", "-q", "--no-verify", "-m", message], repo)
    return run(["git", "rev-parse", "HEAD"], repo).stdout.strip()


def clone(project: Path, dest: Path) -> str:
    """Clone project's HEAD into dest, then mirror its working tree there.

    Returns the commit that holds the working tree as it is on disk.
    """
    head = run(["git", "rev-parse", "HEAD"], project).stdout.strip()
    run(["git", "clone", "-q", "--shared", "--no-checkout", str(project), str(dest)], project)
    run(["git", "checkout", "-q", "--detach", head], dest)
    wanted = set(project_files(project))
    for rel in project_files(dest):
        if rel not in wanted:
            (dest / rel).unlink()
    for rel in wanted:
        target = dest / rel
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(project / rel, target)
    for rel in LINKED_DIRS:
        if (project / rel).is_dir() and not (dest / rel).exists():
            (dest / rel).symlink_to(project / rel, target_is_directory=True)
    return commit(dest, "working tree")


FAILED_RECIPE = re.compile(r"[Rr]ecipe `([\w-]+)` failed")


def judge(canary: Canary, returncode: int, output: str) -> tuple[bool, str]:
    """Did the gate fail at the expected recipe with the expected message?"""
    if returncode == 0:
        return False, "gate passed; the guardrail did not fire"
    failed = FAILED_RECIPE.findall(output)
    if canary.recipe not in failed:
        return False, f"recipe {canary.recipe!r} did not fail (failed: {', '.join(failed) or 'none'})"
    if not re.search(canary.message, output):
        return False, f"output does not match {canary.message!r}"
    return True, f"`{canary.recipe}` failed with /{canary.message}/"


def run_canary(canary: Canary, project: Path, tmp: Path) -> Result:
    start = time.monotonic()
    repo = tmp / canary.name
    try:
        base = clone(project, repo)
        if canary.setup:
            canary.setup(repo)
            base = commit(repo, "canary base")
        canary.mutate(repo)
        if canary.regenerate:
            run(["just", "gen"], repo)
        commit(repo, f"canary: {canary.name}")
        result = run(GATES[canary.gate].format(base=base), repo, check=False)
        output = result.stdout + result.stderr
        ok, detail = judge(canary, result.returncode, output)
    except CanaryError as err:
        ok, detail, output = False, f"setup failed: {err}", str(err)
    return Result(canary.name, canary.gate, ok, detail, time.monotonic() - start, output)


def vacuous(gate: str, output: str, canaries: tuple[Canary, ...] = CANARIES) -> list[str]:
    """Canaries of gate whose message the clean gate's output already matches.

    Such a message proves nothing: the gate prints it without the violation
    (gitleaks prints "no leaks found" on a clean run, for example).
    """
    return [c.name for c in canaries if c.gate == gate and re.search(c.message, output)]


def run_control(gate: str, project: Path, tmp: Path) -> Result:
    start = time.monotonic()
    repo = tmp / f"control-{gate}"
    try:
        base = clone(project, repo)
        result = run(GATES[gate].format(base=base), repo, check=False)
        output = result.stdout + result.stderr
        empty = vacuous(gate, output)
        ok = result.returncode == 0 and not empty
        if result.returncode != 0:
            detail = f"exited {result.returncode} on the unmodified clone"
        elif empty:
            detail = f"the clean output already matches the message of {', '.join(empty)}"
        else:
            detail = "passes unmodified"
    except CanaryError as err:
        ok, detail, output = False, f"setup failed: {err}", str(err)
    return Result(f"control: {gate}", gate, ok, detail, time.monotonic() - start, output)


def report(results: list[Result], head: str) -> str:
    lines = [
        f"Canary run on `{head}` ({time.strftime('%Y-%m-%d %H:%M UTC', time.gmtime())}).",
        "",
        "| Canary | Gate | Result | Detail | Seconds |",
        "| --- | --- | --- | --- | --- |",
    ]
    for r in results:
        detail = r.detail.replace("|", "\\|")
        lines.append(f"| {r.name} | `{GATES[r.gate].format(base='<base>')}` | "
                     f"{'ok' if r.ok else 'FAIL'} | {detail} | {r.seconds:.0f} |")
    return "\n".join(lines) + "\n"


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("--only", default="", help="comma-separated canary names")
    parser.add_argument("--list", action="store_true", help="list the canaries and exit")
    parser.add_argument("--report", type=Path, help="write a Markdown table of the run here")
    parser.add_argument("--keep", action="store_true", help="keep the temporary clones")
    args = parser.parse_args(argv)

    if args.list:
        for c in CANARIES:
            print(f"{c.name:16} {c.gate:10} {c.recipe:14} guardrail {c.guardrail}")
        return 0
    names = {n for n in args.only.split(",") if n}
    unknown = names - {c.name for c in CANARIES}
    if unknown:
        print(f"canaries: unknown canary {', '.join(sorted(unknown))} (see --list)", file=sys.stderr)
        return 2
    selected = [c for c in CANARIES if not names or c.name in names]
    gates = sorted({c.gate for c in selected})

    tmp = Path(tempfile.mkdtemp(prefix="gumption-canaries-"))
    results = []
    try:
        for gate in gates:
            results.append(run_control(gate, ROOT, tmp))
            print_result(results[-1])
        for canary in selected:
            results.append(run_canary(canary, ROOT, tmp))
            print_result(results[-1])
    finally:
        if args.keep:
            print(f"canaries: clones kept in {tmp}")
        else:
            shutil.rmtree(tmp, ignore_errors=True)

    if args.report:
        head = run(["git", "rev-parse", "--short=12", "HEAD"], ROOT).stdout.strip()
        args.report.write_text(report(results, head))
    failed = [r for r in results if not r.ok]
    print(f"canaries: {len(results) - len(failed)}/{len(results)} ok")
    return 1 if failed else 0


def print_result(r: Result) -> None:
    print(f"{'ok  ' if r.ok else 'FAIL'} {r.name} ({r.seconds:.0f}s): {r.detail}", flush=True)
    if not r.ok:
        tail = "\n".join(r.output.splitlines()[-40:])
        print(f"---- last lines of {r.name} ----\n{tail}\n----", flush=True)


if __name__ == "__main__":
    sys.exit(main())
