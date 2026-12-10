#!/usr/bin/env python3
"""Fail when a contract changes without its docs page.

docs/design.md -> Mechanical guardrails 10: "a PR that changes the OpenAPI
spec, a plugin schema, or a config key must touch the matching docs page; CI
checks the pairing." RULES maps each contract path to the docs it needs; a
changed file that matches a rule needs at least one changed file (added,
modified or deleted) among that rule's docs in the same diff.

The diff is the working tree against the base commit
(scripts/contract_base.py), so a local run sees uncommitted edits to tracked
files, and CI sees exactly the PR. Renames count as a delete plus an add, so
moving a contract file also needs its docs.

Where the contracts live (docs/dev/ci.md -> Contract checks has the same table):

- the API: api/openapi.yaml -> any page under docs/api/;
- the event protocol: schema/event.vN.json -> docs/protocol/event-vN.md;
- a plugin's configuration schema: the Go struct in
  plugins/<port>/<name>/config.go (or config_*.go) -> docs/plugins/<port>/<name>.md;
- configuration keys: the config struct in internal/platform/config.go,
  internal/platform/config_*.go or internal/platform/config/ ->
  docs/configuration.md.

Test files (*_test.go) are not contracts. A new contract location is added
to RULES (with a test) by the feature that creates it.

Usage: docs_drift.py [--base REF]
"""
from __future__ import annotations

import argparse
import re
import sys
from dataclasses import dataclass
from pathlib import Path

import contract_base


@dataclass(frozen=True)
class Rule:
    name: str
    # Matches a changed contract path; named groups fill in `docs`.
    pattern: re.Pattern[str]
    # Docs that satisfy the rule: a file path, or a directory ending in "/".
    docs: tuple[str, ...]

    def required(self, path: str) -> tuple[str, ...] | None:
        """The docs a change to path needs, or None if the rule does not apply."""
        if path.endswith("_test.go"):
            return None
        found = self.pattern.fullmatch(path)
        if found is None:
            return None
        return tuple(doc.format(**found.groupdict()) for doc in self.docs)


RULES = (
    Rule("API contract", re.compile(r"api/openapi\.yaml"), ("docs/api/",)),
    Rule(
        "event schema",
        re.compile(r"schema/event\.v(?P<version>[0-9]+)\.json"),
        ("docs/protocol/event-v{version}.md",),
    ),
    Rule(
        "plugin configuration schema",
        re.compile(r"plugins/(?P<port>[^/]+)/(?P<name>[^/]+)/config(_[^/]*)?\.go"),
        ("docs/plugins/{port}/{name}.md",),
    ),
    Rule(
        "configuration keys",
        re.compile(r"internal/platform/(config(_[^/]*)?\.go|config/.+\.go)"),
        ("docs/configuration.md",),
    ),
)


def satisfied(docs: tuple[str, ...], changed: set[str]) -> bool:
    for doc in docs:
        if doc.endswith("/"):
            if any(path.startswith(doc) for path in changed):
                return True
        elif doc in changed:
            return True
    return False


def drift(changed: set[str], rules: tuple[Rule, ...] | None = None) -> list[str]:
    """One message per changed contract file whose docs did not change."""
    problems = []
    for path in sorted(changed):
        for rule in RULES if rules is None else rules:
            docs = rule.required(path)
            if docs is not None and not satisfied(docs, changed):
                wanted = " or ".join(d + ("*" if d.endswith("/") else "") for d in docs)
                problems.append(f"{path} ({rule.name}) changed, but {wanted} did not")
    return problems


def changed_files(project: Path, base: str) -> set[str]:
    result = contract_base.git(project, "diff", "--name-only", "--no-renames", "-z", base, "--")
    if result.returncode != 0:
        raise contract_base.BaseError(f"git diff against {base} failed: {result.stderr.strip()}")
    return {p for p in result.stdout.split("\0") if p}


def check(project: Path, base_ref: str | None) -> int:
    try:
        base = contract_base.resolve(project, base_ref)
        changed = changed_files(project, base)
    except contract_base.BaseError as err:
        print(f"docs-drift: {err}", file=sys.stderr)
        return 2
    problems = drift(changed)
    if not problems:
        print(f"docs-drift: {len(changed)} changed files against {base[:12]}; every contract change has its docs.")
        return 0
    for problem in problems:
        print(f"docs-drift: {problem}", file=sys.stderr)
    print(
        "docs-drift: update the matching docs page in the same PR (docs/dev/ci.md -> Contract checks).",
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
