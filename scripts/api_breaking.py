#!/usr/bin/env python3
"""Fail on a breaking change to the versioned public API.

docs/design.md -> API design: breaking changes need a new version prefix
(`/api/v2`), "enforced in CI by an OpenAPI diff (oasdiff)". This compares
api/openapi.yaml in the working tree with the same file at the base commit
(scripts/contract_base.py; later the last release) and fails when oasdiff
reports a breaking change of severity ERR on a versioned path: /api/vN/...
and /ingest/vN/... (VERSIONED_PATHS). The root probes (/healthz, /readyz) are
not versioned and are not covered.

What oasdiff itself lets through, by design: endpoints marked
`x-stability-level: draft` or `alpha` may change freely, and an endpoint
already marked deprecated at the base may be removed (not before its
`x-sunset` date, if it has one). Both need an
edit to api/openapi.yaml, which is human-owned.

oasdiff reads `.oasdiff.*` from its working directory and $OASDIFF_CONFIG, so
a config file could silently switch the check off. It therefore runs in an
empty temporary directory with that variable removed, and every flag that
matters is passed here.

Usage: api_breaking.py [--base REF]
"""
from __future__ import annotations

import argparse
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

import contract_base

SPEC = "api/openapi.yaml"

# Paths whose compatibility is promised: every versioned prefix.
VERSIONED_PATHS = r"^/(api|ingest)/v[0-9]+(/|$)"

OASDIFF_FLAGS = (
    "--fail-on", "ERR",
    "--match-path", VERSIONED_PATHS,
    "--allow-external-refs=false",
    "--color", "never",
    "--format", "text",
)


def oasdiff(base: bytes, revision: bytes) -> subprocess.CompletedProcess[str]:
    """Run `oasdiff breaking` on two specs, isolated from any oasdiff config."""
    binary = shutil.which("oasdiff")
    if binary is None:
        raise SystemExit("api-breaking: oasdiff is not on PATH (mise install; pinned in mise.toml)")
    env = {k: v for k, v in os.environ.items() if not k.startswith("OASDIFF")}
    with tempfile.TemporaryDirectory(prefix="gumption-oasdiff-") as tmp:
        (Path(tmp) / "base.yaml").write_bytes(base)
        (Path(tmp) / "revision.yaml").write_bytes(revision)
        return subprocess.run(
            [binary, "breaking", "base.yaml", "revision.yaml", *OASDIFF_FLAGS],
            cwd=tmp, env=env, capture_output=True, text=True, check=False,
        )


def check(project: Path, base_ref: str | None) -> int:
    try:
        base = contract_base.resolve(project, base_ref)
        before = contract_base.file_at(project, base, SPEC)
    except contract_base.BaseError as err:
        print(f"api-breaking: {err}", file=sys.stderr)
        return 2
    if before is None:
        print(f"api-breaking: {SPEC} does not exist at the base {base[:12]}; nothing to compare.")
        return 0
    current = project / SPEC
    if not current.is_file():
        print(f"api-breaking: {SPEC} was deleted; that breaks every endpoint.", file=sys.stderr)
        return 1
    result = oasdiff(before, current.read_bytes())
    output = (result.stdout + result.stderr).strip()
    if result.returncode == 0:
        print(f"api-breaking: no breaking change to {SPEC} against {base[:12]}.")
        if output and output != "No changes detected":
            print(output)
        return 0
    print(output, file=sys.stderr)
    if result.returncode != 1:
        print(
            f"api-breaking: oasdiff could not compare the specs (exit {result.returncode}); "
            f"is {SPEC} valid OpenAPI?",
            file=sys.stderr,
        )
        return 1
    print(
        f"api-breaking: {SPEC} breaks the versioned API against {base[:12]} (above). "
        "Make the change compatible, or add it under a new version prefix "
        "(docs/api/conventions.md -> Compatibility).",
        file=sys.stderr,
    )
    return 1


def main(argv: list[str], project: Path = contract_base.ROOT) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--base", help="git commit to compare against (default: see contract_base)")
    args = parser.parse_args(argv)
    return check(project, args.base)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
