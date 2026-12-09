#!/usr/bin/env python3
"""Run go-arch-lint, deep scan included, on packages behind build constraints.

go-arch-lint's deep scan (`allow.deepScan: true` in .go-arch-lint.yml) loads
every package with golang.org/x/tools/go/packages for the host platform with
no build tags. A package whose Go files all need a tag or another GOOS/GOARCH
(`internal/platform/winsvc/` holding only `_windows.go` files, a package that
is only `//go:build prod`) does not load, and the whole check aborts with
"deep scan requires fully type-checked code". A file behind a constraint in a
package that does load is never deep-scanned at all.

This script runs `go-arch-lint check` so that both are checked:

1. The host run. Every directory whose Go files `go list` excludes entirely
   under the host platform gets an empty stub file (`package <name>`, no
   imports, no constraint) in a temporary copy of the project, so deep scan
   loads it and finds nothing in it. go-arch-lint's import check reads every
   file whatever its constraints, so this run checks every import. With no
   such directory and no Go file under a `node_modules` directory,
   go-arch-lint runs on the project itself, unchanged.
2. One run per extra configuration. The non-test Go files the host run does
   not load are planned with scripts/lint_constraints.py (the same choice of
   GOOS/GOARCH, CGO_ENABLED and fewest build tags that `just lint` uses, each
   confirmed by `go list`). go-arch-lint runs again under each configuration
   (GOOS, GOARCH, CGO_ENABLED and `-tags` in GOFLAGS, which go/packages passes
   to `go list`), on a copy stubbed for that configuration, so deep scan
   type-checks those files.

Test files are not planned: deep scan does not load them, and their imports
are checked by the host run.

The check fails when any run fails, and when a non-test file loads under no
configuration (it names the file and why). Each run's output names its
configuration; paths in it are rewritten from the copy to the project.

Limits: a run under an extra configuration deep-scans every package that
loads there, so a package that does not type-check under that configuration
(other than one that loads no file, which is stubbed) fails it, naming the
package. A nested module (a directory with its own go.mod) is not planned or
stubbed; if deep scan cannot load it, go-arch-lint's own error fails the run.
A package whose only Go files are ignored by name (`_x.go`, `.x.go`) is
not a build-constraint case: go-arch-lint's own "no Go files" error fails the
run.

Copies leave out `node_modules` directories: npm packages (web/node_modules,
never in git) can ship Go files (flatted does), which are not this project's
code. go.mod's `ignore ./web/node_modules` keeps them out of `./...`, but
go-arch-lint walks the tree and reports them as belonging to no component.
When such a file exists, the host run uses a copy too. Leaving them out is
not a way around the rules: a project file that imports a package under
`node_modules` fails deep scan, because the copy does not have it.

Usage: arch.py [--project-path DIR]   (run by `just arch`; DIR defaults to
the current directory, which must be the module root)
"""

from __future__ import annotations

import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from dataclasses import dataclass
from pathlib import Path

import lint_constraints as lc

STUB_NAME = "zz_arch_deepscan_stub.go"
EXCLUDED_ALL = "build constraints exclude all Go files"
PACKAGE_CLAUSE = re.compile(r"(?m)^package\s+([A-Za-z_][A-Za-z0-9_]*)")
# Directories never copied: version control and JavaScript dependencies.
SKIP_COPY = (".git", "node_modules")


@dataclass
class Result:
    """One go-arch-lint run."""

    label: str
    status: int
    output: str


def go_dirs(root: Path) -> list[Path]:
    """Every directory under root holding a .go file, as go-arch-lint walks it."""
    found = set()
    for directory, dirs, files in os.walk(root):
        dirs[:] = [d for d in dirs if d not in SKIP_COPY]
        if any(f.endswith(".go") for f in files):
            found.add(Path(directory))
    return sorted(found)


def go_under_skipped(root: Path) -> bool:
    """Whether a directory that copies leave out (node_modules) holds a .go file."""
    for directory, dirs, _ in os.walk(root):
        for d in [d for d in dirs if d in SKIP_COPY]:
            dirs.remove(d)
            if d != ".git" and any((Path(directory) / d).rglob("*.go")):
                return True
    return False


def go_env(config: lc.Config | None) -> dict[str, str]:
    """Environment for go and go-arch-lint under `config` (None: the host)."""
    if config is None:
        return {}
    env = config.env()
    if config.tags:
        env["GOFLAGS"] = " ".join(filter(None, [os.environ.get("GOFLAGS", ""),
                                                "-tags=" + ",".join(config.tags)]))
    return env


def list_dirs(root: Path, dirs: list[Path], config: lc.Config | None) -> list[dict]:
    """`go list -e -json` for each directory, as go/packages loads it (no tests)."""
    if not dirs:
        return []
    patterns = ["./" + d.relative_to(root).as_posix() if d != root else "." for d in dirs]
    proc = lc.run(["go", "list", "-e", "-json=Dir,Name,GoFiles,CgoFiles,IgnoredGoFiles,Error",
                   *patterns], root, go_env(config))
    if proc.returncode != 0:
        raise RuntimeError(f"go list failed:\n{proc.stderr}")
    pkgs = []
    decoder = json.JSONDecoder()
    text, pos = proc.stdout, 0
    while True:
        while pos < len(text) and text[pos].isspace():
            pos += 1
        if pos >= len(text):
            return pkgs
        pkg, pos = decoder.raw_decode(text, pos)
        pkgs.append(pkg)


def excluded_all(pkg: dict) -> bool:
    """Whether every Go file of the package is excluded (deep scan cannot load it)."""
    err = (pkg.get("Error") or {}).get("Err", "")
    return EXCLUDED_ALL in err and not pkg.get("GoFiles") and not pkg.get("CgoFiles")


def stub_package_name(directory: Path, pkg: dict) -> str:
    """The package name a stub in `directory` must declare."""
    for name in sorted(pkg.get("IgnoredGoFiles") or [], key=lambda n: n.endswith("_test.go")):
        path = directory / name
        try:
            match = PACKAGE_CLAUSE.search(path.read_text(encoding="utf-8", errors="replace"))
        except OSError:
            continue
        if match:
            return match.group(1).removesuffix("_test")
    return pkg.get("Name") or directory.name


def stubs_for(root: Path, config: lc.Config | None) -> dict[Path, str]:
    """Directories (relative to root) that need a stub under `config`, with its package name.

    A directory holding only the ruleguard rules files .golangci.yml loads is
    left alone: it keeps its own build tag so it never builds, and its
    component (lint-rules) has deep scan off.
    """
    rules = lc.ruleguard_rules(root) if (root / ".golangci.yml").is_file() else set()
    out = {}
    for pkg in list_dirs(root, go_dirs(root), config):
        if "Dir" not in pkg or not excluded_all(pkg):
            continue
        directory = Path(pkg["Dir"]).resolve()
        rel = directory.relative_to(root.resolve())
        files = {(rel / f).as_posix() for f in os.listdir(directory) if f.endswith(".go")}
        if files and files <= rules:
            continue
        out[rel] = stub_package_name(directory, pkg)
    return out


def host_missed(root: Path) -> list[str]:
    """Non-test Go files (relative to root) that the host configuration does not load."""
    missed = []
    for pkg in list_dirs(root, go_dirs(root), None):
        if "Dir" not in pkg:
            continue
        directory = Path(pkg["Dir"]).resolve()
        for name in pkg.get("IgnoredGoFiles") or []:
            if name.endswith(".go") and not name.endswith("_test.go"):
                missed.append((directory / name).relative_to(root.resolve()).as_posix())
    return sorted(missed)


def copy_project(root: Path, dest: Path) -> None:
    shutil.copytree(root, dest, symlinks=True, ignore=shutil.ignore_patterns(*SKIP_COPY),
                    dirs_exist_ok=True)


def arch_lint(project: Path, config: lc.Config | None) -> subprocess.CompletedProcess[str]:
    return lc.run(["go-arch-lint", "check", "--output-color=false",
                   "--project-path", str(project)], project, go_env(config))


def run_config(root: Path, config: lc.Config | None) -> Result:
    """Run go-arch-lint under `config`, on a stubbed copy when a package needs a stub."""
    label = "host platform, no build tags" if config is None else config.describe()
    stubs = stubs_for(root, config)
    if config is None and not stubs and not go_under_skipped(root):
        proc = arch_lint(root, None)
        return Result(label, proc.returncode, (proc.stdout + proc.stderr).rstrip())
    with tempfile.TemporaryDirectory(prefix="gumption-arch-") as tmp:
        copy = Path(tmp).resolve()
        copy_project(root, copy)
        for rel, name in sorted(stubs.items()):
            target = copy / rel / STUB_NAME
            if target.exists():
                raise RuntimeError(f"{rel / STUB_NAME}: exists; the arch check needs that name for a stub")
            target.write_text(f"package {name}\n")
        proc = arch_lint(copy, config)
        output = (proc.stdout + proc.stderr).rstrip().replace(str(copy), str(root.resolve()))
        if stubs:
            names = ", ".join(sorted(r.as_posix() for r in stubs))
            label += f"; stubbed (no file loads): {names}"
        return Result(label, proc.returncode, output)


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n", 1)[0])
    parser.add_argument("--project-path", default=".")
    args = parser.parse_args(argv)
    root = Path(args.project_path).resolve()
    try:
        missed = host_missed(root)
        plan, _ = lc.build_plan(root, missed) if missed else (lc.Plan(), set())
        results = [run_config(root, None)]
        results += [run_config(root, c) for c in sorted(plan.configs)]
    except (RuntimeError, OSError) as err:
        print(f"arch: {err}", file=sys.stderr)
        return 2
    status = 0
    for path, reason in sorted(plan.unlintable.items()):
        print(f"arch: cannot deep-scan {path}: {reason}", file=sys.stderr)
        status = 1
    for result in results:
        print(f"arch: run under {result.label}")
        if result.output:
            print(result.output)
        if result.status != 0:
            print(f"arch: go-arch-lint failed (exit {result.status}) under {result.label}",
                  file=sys.stderr)
            status = 1
    if status == 0:
        extra_files = sum(len(p) for p in plan.configs.values())
        print(f"arch: ok ({len(results)} run(s); {extra_files} non-test file(s) behind build "
              "constraints deep-scanned under their own configuration)")
    return status


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
