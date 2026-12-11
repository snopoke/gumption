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
- claims:  a Go file outside the generated directories that Go reads as
           generated (go/ast.IsGenerated, the rule golangci-lint's
           `generated: strict` applies), or whose comments before the package
           clause contain "Code generated ... DO NOT EDIT". golangci-lint
           skips generated files, so a hand-written file could otherwise
           escape lint by claiming the header. Go itself is asked
           (GO_IS_GENERATED, run with `go run`), so its comment and
           line-ending rules apply exactly; the Python reader is a second,
           looser opinion, and either one reporting a file fails the check.

The project itself is never modified. Generated directories hold generated
files only; hand-written code goes elsewhere.

Run by `just gen-check` (part of `just check`). Fix a failure with
`just gen` and commit the result.
"""
from __future__ import annotations

import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

# Directories whose every file `just gen` writes. Add one with each generator.
GENERATED_DIRS = ("internal/api/gen", "web/src/api/gen", "internal/metastore/postgres/sqlcgen")

# Single files that `just gen` writes in full, outside the generated
# directories: the configuration reference (m1-001), generated from the
# Config struct by internal/platform/config/configref.
GENERATED_FILES = ("docs/configuration.md",)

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

# Prints each named file that go/ast.IsGenerated reports as generated.
# Standard library only, so `go run` needs no module.
# Reads NUL-separated paths on stdin and writes, NUL-separated, each one that
# go/ast.IsGenerated reports as generated. NUL cannot occur in a path, so a
# "\r" or "\n" in a file name cannot split or rename it. A syntax error is
# skipped: golangci-lint makes the same ParseFile call and fails on it, so
# such a file cannot escape lint. Any other error (open, read) exits 1, so
# the Go reader never turns itself off silently. Standard library only, so
# `go run` needs no module.
GO_IS_GENERATED = """package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io"
	"os"
)

func main() {
	in, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, p := range bytes.Split(in, []byte{0}) {
		if len(p) == 0 {
			continue
		}
		path := string(p)
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.PackageClauseOnly|parser.ParseComments)
		var syntax scanner.ErrorList
		if errors.As(err, &syntax) {
			continue
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "%q: %v\\n", path, err)
			os.Exit(1)
		}
		if ast.IsGenerated(f) {
			os.Stdout.WriteString(path + "\\x00")
		}
	}
}
"""


def go_generated(root: Path, rels: list[str]) -> set[str]:
    """The files among rels (relative to root) that Go reads as generated.

    Raises RuntimeError (or OSError when `go` is missing) if the helper fails.
    """
    if not rels:
        return set()
    with tempfile.TemporaryDirectory(prefix="gen-check-go-") as tmp:
        prog = Path(tmp) / "isgenerated.go"
        prog.write_text(GO_IS_GENERATED)
        env = dict(os.environ, GO111MODULE="off", GOFLAGS="")
        res = subprocess.run(["go", "run", str(prog)], cwd=root, env=env,
                             input=b"".join(r.encode() + b"\0" for r in rels), capture_output=True)
    if res.returncode != 0:
        raise RuntimeError(f"go/ast.IsGenerated helper failed (exit {res.returncode}): "
                           f"{res.stderr.decode(errors='replace')}")
    return {p.decode() for p in res.stdout.split(b"\0") if p}


def claims_generated(text: str) -> bool:
    """True if a comment before the package clause says "Code generated ... DO NOT EDIT".

    Walks comments the way Go's scanner does: lines end at "\n" only
    (other Unicode line breaks are part of a // comment), a /* */ comment
    may hold "package" without ending the header, and the first token that
    is not a comment ends the scan. Looser than go/ast.IsGenerated in what
    counts as a claim (anywhere in a comment, with or without the trailing
    period). go_generated asks Go itself; this reader is the second opinion.
    """
    i, n = 0, len(text)
    while i < n:
        if text.startswith("//", i):
            end = text.find("\n", i)
            end = n if end < 0 else end
        elif text.startswith("/*", i):
            end = text.find("*/", i + 2)
            end = n if end < 0 else end + 2
        elif text[i] in " \t\r\n\ufeff":
            i += 1
            continue
        else:
            return False  # the package clause (or anything else) ends the header
        if any(CLAIM.search(line) for line in text[i:end].replace("\r", "").split("\n")):
            return True
        i = end
    return False


def false_claims(root: Path, gen_dirs: tuple[str, ...]) -> list[str]:
    """Go files outside gen_dirs that claim to be generated (go_generated or claims_generated)."""
    rels = [rel for rel in project_files(root)
            if rel.endswith(".go") and not any(rel.startswith(d + "/") for d in gen_dirs)]
    problems = []
    try:
        by_go = go_generated(root, rels)
    except (RuntimeError, OSError) as e:
        by_go = set()
        problems.append(f"claims: cannot ask Go which files are generated ({e}); fix that first")
    for rel in rels:
        # Bytes, not read_text(): no newline translation, so a lone "\r" stays
        # inside its comment as it does for Go; invalid UTF-8 cannot hide a file.
        text = (root / rel).read_bytes().decode("utf-8", errors="replace")
        if rel in by_go or claims_generated(text):
            problems.append(f"claims: {rel} has the generated-code header but is outside "
                            f"the generated directories ({', '.join(gen_dirs)}); lint skips it")
    return problems


def compare_file(rel: str, root: Path, copy: Path) -> list[str]:
    """Compare one generated file of the copy with the project's."""
    regenerated, committed = copy / rel, root / rel
    if not regenerated.is_file():
        return [f"missing: {rel} is a generated file, but `just gen` no longer writes it"]
    if not committed.is_file():
        return [f"missing: {rel} (`just gen` writes it; the repo does not have it)"]
    if regenerated.read_bytes() != committed.read_bytes():
        return [f"stale: {rel} (differs from what `just gen` writes; never edit generated files)"]
    return []


def check(root: Path, gen_cmd: tuple[str, ...] = GEN_CMD,
          gen_dirs: tuple[str, ...] = GENERATED_DIRS,
          linked: tuple[str, ...] = LINKED_DIRS,
          gen_files: tuple[str, ...] = GENERATED_FILES) -> list[str]:
    with tempfile.TemporaryDirectory(prefix="gen-check-") as tmp:
        copy = Path(tmp)
        copy_project(root, copy, linked)
        # Remove the generated files from the copy, so a generator that stops
        # writing one is reported instead of comparing the committed bytes
        # with themselves.
        for rel in gen_files:
            (copy / rel).unlink(missing_ok=True)
        res = subprocess.run(list(gen_cmd), cwd=copy, capture_output=True, text=True)
        if res.returncode != 0:
            return [f"`{' '.join(gen_cmd)}` failed (exit {res.returncode}):\n{res.stdout}{res.stderr}"]
        problems = false_claims(root, gen_dirs)
        for d in gen_dirs:
            problems += compare(d, snapshot(copy / d), snapshot(root / d))
        for rel in gen_files:
            problems += compare_file(rel, root, copy)
        return problems


def main() -> int:
    problems = check(ROOT)
    if problems:
        print("gen-check: generated code is not what `just gen` writes:", file=sys.stderr)
        for p in problems:
            print(f"  {p}", file=sys.stderr)
        print("Run `just gen` and commit the result.", file=sys.stderr)
        return 1
    print(f"gen-check: ok ({', '.join(GENERATED_DIRS + GENERATED_FILES)} match `just gen`)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
