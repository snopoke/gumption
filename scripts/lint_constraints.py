#!/usr/bin/env python3
"""Lint the Go files that the default lint run never sees.

`golangci-lint run ./...` loads packages for the host platform with no build
tags, so a file behind `//go:build prod`, a `_windows.go` file or a
`_darwin_arm64.go` file is never type-checked or linted: an 81-line function
or an unchecked error in it passes `just check`. `go build` and `go vet` skip
it too.

This script closes that gap. For every hand-written Go file it is given:

1. `go list` (host platform, no tags) says whether the default run already
   loads it. Most files are done here.
2. For each file it does not load, the script reads the file's constraints
   (the `//go:build` line and a GOOS/GOARCH file-name suffix) and picks a
   configuration that satisfies them: a GOOS/GOARCH pair from
   `go tool dist list`, CGO_ENABLED, and the fewest custom build tags. The
   host platform is preferred, then other GOOS on the host's GOARCH, then the
   remaining pairs in `go tool dist list` order.
3. `go list` under that configuration must then load the file; the script's
   reading of the constraints is only a guess that Go confirms.
4. golangci-lint runs with the same config (.golangci.yml) under each
   configuration, on the packages that hold those files.

A file that no configuration loads (`//go:build linux && windows`, a GOOS
that `go tool dist list` does not offer, a file in a nested module) makes the
script fail and name the file. So does any golangci-lint finding, warning or
error in a run. `//go:build ignore` is never set as a tag (with it, the
standard library's own ignored files load and type-checking breaks), so such a
file fails by name too; give generators a tag of their own. Go files under `testdata/` and `_`-prefixed directories, which
`./...` skips, are linted too: naming their directory loads them.

One kind of file is exempt: the ruleguard rules files that .golangci.yml
loads (`gocritic.settings.ruleguard.rules`). They are written in ruleguard's
DSL, keep their own build tag so they never build, and are linted as rules:
golangci-lint fails to start if one does not parse. The exemption is read
from .golangci.yml (human-owned), not listed here.

Usage: lint_constraints.py FILE...   (run by `just lint` on every Go file,
from the module root)
"""

from __future__ import annotations

import itertools
import json
import os
import re
import subprocess
import sys
from collections.abc import Callable, Iterable
from dataclasses import dataclass, field
from pathlib import Path

# go/build/syslist.go (Go 1.27): every GOOS and GOARCH a file name or build
# constraint can name, whether or not the toolchain can target it.
KNOWN_OS = frozenset(
    "aix android darwin dragonfly freebsd hurd illumos ios js linux nacl netbsd "
    "openbsd plan9 solaris wasip1 windows zos".split()
)
KNOWN_ARCH = frozenset(
    "386 amd64 amd64p32 arm armbe arm64 arm64be loong64 mips mipsle mips64 "
    "mips64le mips64p32 mips64p32le ppc ppc64 ppc64le riscv riscv64 s390 s390x "
    "sparc sparc64 wasm".split()
)
UNIX_OS = frozenset(
    "aix android darwin dragonfly freebsd hurd illumos ios linux netbsd openbsd "
    "solaris".split()
)
# GOOS values that also satisfy another GOOS (go/build matchTag).
IMPLIED_OS = {"android": "linux", "illumos": "solaris", "ios": "darwin"}
# Identifiers the configuration decides; every other one is a custom tag.
RESERVED = KNOWN_OS | KNOWN_ARCH | {"unix", "cgo", "gc", "gccgo"}
# Never set as a build tag: the standard library has `//go:build ignore`
# generators of its own, so with -tags=ignore golangci-lint cannot load it.
NEVER_SET = frozenset({"ignore"})
IGNORE_REASON = ("`//go:build ignore` files cannot be linted: with -tags=ignore the "
                 "standard library's own ignored files load and type-checking fails. "
                 "Give a generator a tag of its own (e.g. `//go:build generate`)")
RELEASE_TAG = re.compile(r"^go1\.\d+$")
# More custom tags than this in one expression is not worth searching.
MAX_CUSTOM_TAGS = 8

RULES_SETTING = re.compile(r"^[ \t]*rules:[ \t]*[\"']?([^\"'#\n]+)", re.MULTILINE)


class ConstraintError(ValueError):
    """A build constraint the script cannot read."""


@dataclass(frozen=True, order=True)
class Config:
    """One way to load packages: platform, cgo and build tags."""

    goos: str
    goarch: str
    cgo: bool
    tags: tuple[str, ...] = ()

    def env(self) -> dict[str, str]:
        return {"GOOS": self.goos, "GOARCH": self.goarch,
                "CGO_ENABLED": "1" if self.cgo else "0"}

    def describe(self) -> str:
        tags = ",".join(self.tags) or "none"
        return f"GOOS={self.goos} GOARCH={self.goarch} CGO_ENABLED={int(self.cgo)} tags={tags}"


@dataclass
class Plan:
    """Which configuration lints which file, and the files nothing can lint."""

    configs: dict[Config, list[str]] = field(default_factory=dict)
    unlintable: dict[str, str] = field(default_factory=dict)


# ---------------------------------------------------------------------------
# Build constraints


def build_expression(source: str) -> str | None:
    """The `//go:build` expression of a file, or None if it has none.

    Like go/build, only line comments before the package clause count.
    """
    found = []
    in_block = False
    for line in source.splitlines():
        stripped = line.strip()
        if in_block:
            in_block = "*/" not in stripped
            continue
        if stripped.startswith("/*"):
            in_block = "*/" not in stripped[2:]
            continue
        if stripped == "" or stripped.startswith("//"):
            match = re.match(r"^//go:build(?:\s+(.*))?$", stripped)
            if match:
                found.append((match.group(1) or "").strip())
            continue
        break  # the package clause or anything else ends the header
    if len(found) > 1:
        raise ConstraintError("more than one //go:build line")
    if found and not found[0]:
        raise ConstraintError("empty //go:build line")
    return found[0] if found else None


Expr = Callable[[Callable[[str], bool]], bool]

TOKEN = re.compile(r"\s*(\(|\)|!|&&|\|\||[A-Za-z0-9_.]+)")


def parse_expression(text: str) -> tuple[Expr, frozenset[str]]:
    """Parse a //go:build expression; return an evaluator and its identifiers."""
    tokens = []
    pos = 0
    while pos < len(text):
        match = TOKEN.match(text, pos)
        if not match:
            if text[pos:].strip() == "":
                break
            raise ConstraintError(f"cannot read build expression {text!r}")
        tokens.append(match.group(1))
        pos = match.end()
    idents = frozenset(t for t in tokens if t not in {"(", ")", "!", "&&", "||"})
    index = 0

    def peek() -> str | None:
        return tokens[index] if index < len(tokens) else None

    def take(expected: str | None = None) -> str:
        nonlocal index
        token = peek()
        if token is None or (expected is not None and token != expected):
            raise ConstraintError(f"cannot read build expression {text!r}")
        index += 1
        return token

    def parse_or() -> Expr:
        parts = [parse_and()]
        while peek() == "||":
            take()
            parts.append(parse_and())
        return lambda has: any(p(has) for p in parts)

    def parse_and() -> Expr:
        parts = [parse_not()]
        while peek() == "&&":
            take()
            parts.append(parse_not())
        return lambda has: all(p(has) for p in parts)

    def parse_not() -> Expr:
        if peek() == "!":
            take()
            inner = parse_not()
            return lambda has: not inner(has)
        if peek() == "(":
            take()
            inner = parse_or()
            take(")")
            return inner
        token = take()
        if token in {")", "&&", "||"}:
            raise ConstraintError(f"cannot read build expression {text!r}")
        return lambda has: has(token)

    expr = parse_or()
    if index != len(tokens):
        raise ConstraintError(f"cannot read build expression {text!r}")
    return expr, idents


def name_constraint(path: str) -> tuple[str | None, str | None]:
    """The GOOS and GOARCH a file name requires (go/build goodOSArchFile)."""
    name = Path(path).name.split(".", 1)[0]
    if "_" not in name:
        return None, None
    parts = name[name.index("_"):].split("_")
    if parts[-1] == "test":
        parts = parts[:-1]
    if len(parts) >= 2 and parts[-2] in KNOWN_OS and parts[-1] in KNOWN_ARCH:
        return parts[-2], parts[-1]
    if parts and parts[-1] in KNOWN_OS:
        return parts[-1], None
    if parts and parts[-1] in KNOWN_ARCH:
        return None, parts[-1]
    return None, None


def os_matches(required: str, goos: str) -> bool:
    return goos == required or IMPLIED_OS.get(goos) == required


def tag_set(config: Config, release_tags: frozenset[str]) -> Callable[[str], bool]:
    """Whether a build-constraint identifier is true under `config`."""

    def has(tag: str) -> bool:
        if tag in config.tags or tag in release_tags or tag == "gc":
            return True
        if tag == "cgo":
            return config.cgo
        if tag == "unix":
            return config.goos in UNIX_OS
        if tag == config.goarch:
            return True
        return os_matches(tag, config.goos)

    return has


def satisfies(path: str, expression: str | None, config: Config,
              release_tags: frozenset[str]) -> bool:
    goos, goarch = name_constraint(path)
    if goos is not None and not os_matches(goos, config.goos):
        return False
    if goarch is not None and goarch != config.goarch:
        return False
    if expression is None:
        return True
    expr, _ = parse_expression(expression)
    return expr(tag_set(config, release_tags))


def candidates(expression: str | None, pairs: list[tuple[str, str]],
               host: tuple[str, str], host_cgo: bool,
               never_set: frozenset[str] = NEVER_SET) -> Iterable[Config]:
    """Configurations to try, in order of preference."""
    custom: list[str] = []
    if expression is not None:
        _, idents = parse_expression(expression)
        custom = sorted(i for i in idents
                        if i not in RESERVED | never_set and not RELEASE_TAG.match(i))
    if len(custom) > MAX_CUSTOM_TAGS:
        raise ConstraintError(f"more than {MAX_CUSTOM_TAGS} custom build tags")
    # The host pair first, then pairs on the host's GOARCH, then the rest.
    ordered = sorted(set(pairs) | {host},
                     key=lambda p: (p != host, p[1] != host[1], pairs.index(p) if p in pairs else 0))
    for size in range(len(custom) + 1):
        for tags in itertools.combinations(custom, size):
            for goos, goarch in ordered:
                default_cgo = host_cgo and (goos, goarch) == host
                for cgo in (default_cgo, not default_cgo):
                    yield Config(goos, goarch, cgo, tags)


def plan(files: dict[str, str], pairs: list[tuple[str, str]], host: tuple[str, str],
         host_cgo: bool, release_tags: frozenset[str]) -> Plan:
    """Pick a configuration for each file in `files` ({path: source})."""
    result = Plan()
    for path in sorted(files):
        try:
            expression = build_expression(files[path])
            chosen = next((c for c in candidates(expression, pairs, host, host_cgo)
                           if satisfies(path, expression, c, release_tags)), None)
        except ConstraintError as err:
            result.unlintable[path] = str(err)
            continue
        if chosen is None:
            # The ignore reason only if setting `ignore` would have loaded it.
            needs_ignore = any(satisfies(path, expression, c, release_tags) for c in
                               candidates(expression, pairs, host, host_cgo, frozenset()))
            result.unlintable[path] = IGNORE_REASON if needs_ignore else (
                "no GOOS/GOARCH from `go tool dist list` and no build tags satisfy its constraints")
            continue
        result.configs.setdefault(chosen, []).append(path)
    return result


# ---------------------------------------------------------------------------
# The go tool and golangci-lint


def run(cmd: list[str], cwd: Path, env: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, cwd=cwd, capture_output=True, text=True, check=False,
                          env={**os.environ, **(env or {})})


def go_env(root: Path) -> tuple[tuple[str, str], bool, frozenset[str]]:
    proc = run(["go", "list", "-f", "{{context.GOOS}} {{context.GOARCH}} {{context.CgoEnabled}} "
                "{{join context.ReleaseTags \",\"}}", "runtime"], root)
    if proc.returncode != 0:
        raise RuntimeError(f"go list failed:\n{proc.stderr}")
    goos, goarch, cgo, tags = proc.stdout.split()
    return (goos, goarch), cgo == "true", frozenset(tags.split(","))


def dist_pairs(root: Path) -> list[tuple[str, str]]:
    proc = run(["go", "tool", "dist", "list"], root)
    if proc.returncode != 0:
        raise RuntimeError(f"go tool dist list failed:\n{proc.stderr}")
    return [tuple(line.split("/", 1)) for line in proc.stdout.split()]  # type: ignore[misc]


def loaded_files(root: Path, patterns: list[str], config: Config | None = None) -> set[str]:
    """Files (relative to root) that `go list` loads for lint, tests included."""
    cmd = ["go", "list", "-e", "-json=Dir,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles"]
    env = None
    if config is not None:
        env = config.env()
        if config.tags:
            cmd.append("-tags=" + ",".join(config.tags))
    proc = run(cmd + patterns, root, env)
    if proc.returncode != 0:
        raise RuntimeError(f"go list failed:\n{proc.stderr}")
    loaded = set()
    decoder = json.JSONDecoder()
    text, pos = proc.stdout, 0
    while pos < len(text):
        while pos < len(text) and text[pos].isspace():
            pos += 1
        if pos >= len(text):
            break
        pkg, pos = decoder.raw_decode(text, pos)
        if "Dir" not in pkg:
            continue  # a pattern go list could not resolve, e.g. a nested module
        directory = Path(pkg["Dir"])
        for key in ("GoFiles", "CgoFiles", "TestGoFiles", "XTestGoFiles"):
            for name in pkg.get(key) or []:
                loaded.add((directory / name).resolve().relative_to(root.resolve()).as_posix())
    return loaded


def ruleguard_rules(root: Path) -> set[str]:
    """The ruleguard rules files .golangci.yml loads, relative to root."""
    text = (root / ".golangci.yml").read_text()
    exempt = set()
    for match in RULES_SETTING.finditer(text):
        for item in match.group(1).split(","):
            item = item.strip().replace("${base-path}/", "").replace("${config-path}/", "")
            if item.endswith(".go"):
                exempt.add(Path(item).as_posix())
    return exempt


def package_patterns(paths: list[str]) -> list[str]:
    return sorted({"./" + (Path(p).parent.as_posix()) for p in paths})


def lint_command(config: Config, paths: list[str], extra: list[str]) -> list[str]:
    cmd = ["golangci-lint", "run", "--config", ".golangci.yml", *extra]
    if config.tags:
        cmd.append("--build-tags=" + ",".join(config.tags))
    return cmd + ["--", *package_patterns(paths)]


def build_plan(root: Path, files: list[str]) -> tuple[Plan, set[str]]:
    """Plan the extra lint runs for `files`; return the plan and the exempt files.

    The plan holds only files the default run misses, each confirmed by
    `go list` under its configuration; files `go list` still does not load
    are moved to `unlintable`.
    """
    exempt = ruleguard_rules(root) & set(files)
    default = loaded_files(root, ["./..."])
    missed = sorted(set(files) - default - exempt)
    if not missed:
        return Plan(), exempt
    host, host_cgo, release_tags = go_env(root)
    sources = {p: (root / p).read_text(encoding="utf-8", errors="replace") for p in missed}
    result = plan(sources, dist_pairs(root), host, host_cgo, release_tags)
    for config, paths in list(result.configs.items()):
        loaded = loaded_files(root, package_patterns(paths), config)
        kept = [p for p in paths if p in loaded]
        for p in paths:
            if p not in loaded:
                result.unlintable[p] = f"`go list` does not load it under {config.describe()}"
        if kept:
            result.configs[config] = kept
        else:
            del result.configs[config]
    return result, exempt


def main(argv: list[str]) -> int:
    root = Path.cwd()
    files = sorted({Path(f).as_posix().removeprefix("./") for f in argv})
    try:
        result, exempt = build_plan(root, files)
    except (RuntimeError, OSError) as err:
        print(f"lint constraints: {err}", file=sys.stderr)
        return 2
    status = 0
    for path, reason in sorted(result.unlintable.items()):
        print(f"lint constraints: cannot lint {path}: {reason}", file=sys.stderr)
        status = 1
    for config, paths in sorted(result.configs.items()):
        print(f"lint constraints: {config.describe()}: {', '.join(paths)}")
        proc = run(lint_command(config, paths, []), root, config.env())
        out = (proc.stdout + proc.stderr).rstrip()
        if out:
            print(out)
        if proc.returncode != 0 or re.search(r"level=(warning|error)", out):
            status = 1
    extra = sum(len(p) for p in result.configs.values())
    if status == 0:
        print(f"lint constraints: ok ({len(files)} files, {extra} behind build constraints, "
              f"{len(exempt)} ruleguard rules file(s) exempt)")
    return status


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
