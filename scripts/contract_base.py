"""The git commit that the contract checks compare against.

Shared by scripts/api_breaking.py and scripts/docs_drift.py. The base is, in
order: the --base argument, $BASE_SHA (CI sets it to the PR's base commit, or
to the previous tip of main on a push), or the merge base of HEAD and
origin/main (a local run on a feature branch). A base that cannot be resolved
is an error, never a silent pass.
"""
from __future__ import annotations

import os
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

DEFAULT_UPSTREAM = "origin/main"


class BaseError(Exception):
    """The base commit could not be resolved."""


def git(project: Path, *args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        ["git", "-C", str(project), *args], capture_output=True, text=True, check=False
    )


def resolve(project: Path, base: str | None) -> str:
    """Return the full SHA of the base commit."""
    ref = base or os.environ.get("BASE_SHA", "").strip()
    if ref:
        if set(ref) == {"0"}:
            raise BaseError(f"base {ref} is the null commit (a new branch); pass --base")
        found = git(project, "rev-parse", "--verify", "--quiet", f"{ref}^{{commit}}")
        if found.returncode != 0:
            raise BaseError(
                f"base {ref} is not a commit here; fetch it (CI: actions/checkout fetch-depth: 0)"
            )
        return found.stdout.strip()
    merged = git(project, "merge-base", "HEAD", DEFAULT_UPSTREAM)
    if merged.returncode != 0:
        raise BaseError(
            f"no base: pass --base REF, set BASE_SHA, or fetch {DEFAULT_UPSTREAM} "
            f"({merged.stderr.strip() or 'no merge base'})"
        )
    return merged.stdout.strip()


def file_at(project: Path, commit: str, path: str) -> bytes | None:
    """The contents of path at commit, or None if it did not exist there."""
    result = subprocess.run(
        ["git", "-C", str(project), "show", f"{commit}:{path}"], capture_output=True, check=False
    )
    if result.returncode != 0:
        listed = git(project, "ls-tree", "--name-only", commit, "--", path)
        if listed.returncode == 0 and not listed.stdout.strip():
            return None
        raise BaseError(f"cannot read {path} at {commit}: {result.stderr.decode().strip()}")
    return result.stdout
