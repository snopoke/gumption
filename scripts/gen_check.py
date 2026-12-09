#!/usr/bin/env python3
"""Fail if committed generated code differs from what `just gen` writes.

docs/design.md -> Mechanical guardrails 3: generated code is never edited by
hand; CI regenerates it and fails on any difference. This script copies the
project as it is on disk (tracked and untracked files that git does not
ignore, uncommitted edits included) to a temporary directory, runs `just gen`
there, and compares every file under each generated directory, both ways:

- stale:   the file in the repo differs from the regenerated one (hand-edited,
           or the contract changed and `just gen` was not run);
- missing: `just gen` writes a file the repo does not have;
- extra:   the repo has a file in a generated directory that `just gen` does
           not write (for example the output of a removed generator);
- claims:  a Go file outside the generated directories has a line that
           says "Code generated ... DO NOT EDIT" before its package clause.
           golangci-lint skips files that Go reads as generated, so a
           hand-written file could escape lint by claiming the header. This
           reader over-approximates Go's (go/ast.IsGenerated): a leading
           block comment, CRLF line ends or the text inside a block comment
           do not hide a claim.

The project itself is never modified. Generated directories hold generated
files only; hand-written code goes elsewhere.

Run by `just gen-check` (part of `just check`). Fix a failure with
`just gen` and commit the result.
"""
from __future__ import annotations

import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

# Directories whose every file `just gen` writes. Add one with each generator.
GENERATED_DIRS = ("internal/api/gen", "web/src/api/gen", "internal/metastore/postgres/sqlcgen")

# Installed dependencies a generator needs, linked into the copy (git ignores
# them, so they are not copied): openapi-typescript runs from web/node_modules.
LINKED_DIRS = ("web/node_modules",)

GEN_CMD = ("just", "gen")


def project_files(root: Path) -> list[str]:
    """Tracked and untracked, not ignored, existing files, relative to root."""
    out = subprocess.run(
        ["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"],
        cwd=root, check=True, capture_output=True,
    ).stdout.decode()
    return sorted(f for f in out.split("\0") if f and (root / f).is_file())


def copy_project(root: Path, dest: Path, linked: tuple[str, ...] = LINKED_DIRS) -> None:
    for rel in project_files(root):
        target = dest / rel
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(root / rel, target)
    for rel in linked:
        if (root / rel).is_dir():
            (dest / rel).parent.mkdir(parents=True, exist_ok=True)
            (dest / rel).symlink_to(root / rel, target_is_directory=True)


def snapshot(directory: Path) -> dict[str, bytes]:
    """Relative path -> content of every file under directory."""
    if not directory.is_dir():
        return {}
    return {
        p.relative_to(directory).as_posix(): p.read_bytes()
        for p in sorted(directory.rglob("*")) if p.is_file()
    }


def compare(gen_dir: str, regenerated: dict[str, bytes], committed: dict[str, bytes]) -> list[str]:
    problems = []
    for rel in sorted(regenerated.keys() | committed.keys()):
        path = f"{gen_dir}/{rel}"
        if rel not in committed:
            problems.append(f"missing: {path} (`just gen` writes it; the repo does not have it)")
        elif rel not in regenerated:
            problems.append(f"extra: {path} (in a generated directory, but `just gen` does not write it)")
        elif regenerated[rel] != committed[rel]:
            problems.append(f"stale: {path} (differs from what `just gen` writes; never edit generated code)")
    return problems


CLAIM = re.compile(r"Code generated .* DO NOT EDIT")
PACKAGE = re.compile(r"^\s*package\s")


def claims_generated(text: str) -> bool:
    """True if a line before the package clause claims generated code.

    Deliberately looser than Go's rule, so that nothing Go or golangci-lint
    treats as generated is missed; a hand-written file has no reason to
    say "Code generated ... DO NOT EDIT" before `package` at all.
    """
    for line in text.splitlines():
        if PACKAGE.match(line):
            return False
        if CLAIM.search(line):
            return True
    return False


def false_claims(root: Path, gen_dirs: tuple[str, ...]) -> list[str]:
    """Go files outside gen_dirs whose header says they are generated."""
    problems = []
    for rel in project_files(root):
        if not rel.endswith(".go") or any(rel.startswith(d + "/") for d in gen_dirs):
            continue
        try:
            text = (root / rel).read_text(encoding="utf-8")
        except UnicodeDecodeError:
            continue
        if claims_generated(text):
            problems.append(f"claims: {rel} has the generated-code header but is outside "
                            f"the generated directories ({', '.join(gen_dirs)}); lint skips it")
    return problems


def check(root: Path, gen_cmd: tuple[str, ...] = GEN_CMD,
          gen_dirs: tuple[str, ...] = GENERATED_DIRS,
          linked: tuple[str, ...] = LINKED_DIRS) -> list[str]:
    with tempfile.TemporaryDirectory(prefix="gen-check-") as tmp:
        copy = Path(tmp)
        copy_project(root, copy, linked)
        res = subprocess.run(list(gen_cmd), cwd=copy, capture_output=True, text=True)
        if res.returncode != 0:
            return [f"`{' '.join(gen_cmd)}` failed (exit {res.returncode}):\n{res.stdout}{res.stderr}"]
        problems = false_claims(root, gen_dirs)
        for d in gen_dirs:
            problems += compare(d, snapshot(copy / d), snapshot(root / d))
        return problems


def main() -> int:
    problems = check(ROOT)
    if problems:
        print("gen-check: generated code is not what `just gen` writes:", file=sys.stderr)
        for p in problems:
            print(f"  {p}", file=sys.stderr)
        print("Run `just gen` and commit the result.", file=sys.stderr)
        return 1
    print(f"gen-check: ok ({', '.join(GENERATED_DIRS)} match `just gen`)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
