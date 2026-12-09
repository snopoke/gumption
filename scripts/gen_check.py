#!/usr/bin/env python3
"""Fail if generated code is not exactly what `just gen` produces.

docs/design.md -> Mechanical guardrails 3: generated code is regenerated in CI
and any difference fails the build. This script:

1. copies the working tree (tracked and untracked files, not ignored ones)
   into a temporary directory, so the real tree is never touched;
2. deletes, in the copy, every file that claims to be generated (a Go file
   with the standard "// Code generated ... DO NOT EDIT." header before its
   package clause, as scripts/check_nolint.py reads it);
3. runs the generators there (`just gen`);
4. compares the copy with the working tree, file by file.

Any difference fails, naming the file:
  - changed: a generated file was edited by hand, or the generator input
    (api/openapi.yaml, the generator config or version) changed without
    regenerating;
  - missing: the generators write a file the tree does not have;
  - not produced by `just gen`: a file claims the generated header but no
    generator writes it. golangci-lint skips files with that header, so a
    hand-written file could otherwise escape lint by claiming it.

Run by `just gen-check` (part of `just check`). Tests: scripts/test_gen_check.py.
"""

from __future__ import annotations

import argparse
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from check_nolint import is_generated  # noqa: E402

ROOT = Path(__file__).resolve().parent.parent
GEN_CMD = ("just", "gen")


def tree_files(root: Path) -> list[str]:
    """Tracked and untracked (not ignored) files that exist, relative to root."""
    out = subprocess.run(
        ["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"],
        cwd=root, check=True, capture_output=True,
    ).stdout.decode()
    return sorted(p for p in out.split("\0") if p and (root / p).is_file())


def claims_generated(path: Path) -> bool:
    if path.suffix != ".go":
        return False
    try:
        return is_generated(path.read_text(encoding="utf-8"))
    except UnicodeDecodeError:
        return False


def all_files(root: Path) -> set[str]:
    return {str(p.relative_to(root)) for p in root.rglob("*") if p.is_file()}


def compare(tree: Path, files: list[str], copy: Path, claimed: set[str]) -> list[str]:
    """Problems found comparing the regenerated copy with the tree."""
    problems = []
    regenerated = all_files(copy)
    for rel in sorted(regenerated | set(files)):
        in_tree, in_copy = rel in files, rel in regenerated
        if in_tree and not in_copy:
            if rel in claimed:
                problems.append(f"{rel}: claims to be generated but `just gen` does not produce it")
            else:
                problems.append(f"{rel}: deleted by `just gen`")
        elif in_copy and not in_tree:
            problems.append(f"{rel}: missing; `just gen` produces it (run `just gen` and commit it)")
        elif (tree / rel).read_bytes() != (copy / rel).read_bytes():
            problems.append(f"{rel}: differs from `just gen` output (never edit generated files; "
                            "change the input and run `just gen`)")
    return problems


def check(tree: Path, gen_cmd: tuple[str, ...]) -> list[str]:
    files = tree_files(tree)
    with tempfile.TemporaryDirectory(prefix="gumption-gen-check-") as tmp:
        copy = Path(tmp) / "tree"
        for rel in files:
            dst = copy / rel
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(tree / rel, dst)
        claimed = {rel for rel in files if claims_generated(copy / rel)}
        for rel in claimed:
            (copy / rel).unlink()
        env = dict(os.environ, GIT_CEILING_DIRECTORIES=tmp)
        result = subprocess.run(list(gen_cmd), cwd=copy, env=env, capture_output=True, text=True)
        if result.returncode != 0:
            return [f"`{' '.join(gen_cmd)}` failed ({result.returncode}):\n{result.stdout}{result.stderr}"]
        return compare(tree, files, copy, claimed)


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n", 1)[0])
    parser.add_argument("--root", type=Path, default=ROOT, help="tree to check (default: this repository)")
    parser.add_argument("gen", nargs="*", help="generator command (default: just gen)")
    args = parser.parse_args(argv)
    problems = check(args.root.resolve(), tuple(args.gen) or GEN_CMD)
    for p in problems:
        print(f"gen-check: {p}", file=sys.stderr)
    if problems:
        return 1
    print("gen-check: ok (generated files match `just gen`)")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
