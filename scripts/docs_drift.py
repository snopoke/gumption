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
- environment configuration keys: a `GUMPTION_*` literal in non-test Go
  code. When the set of these keys differs from the base (a key added,
  removed or renamed), a changed line of a user docs page (DOCS_PAGES:
  README.md and docs/**/*.md, minus the records in NOT_DOCS) must name each
  added or removed key. This covers the keys that are Go literals, such as
  GUMPTION_INGEST_KEY and GUMPTION_CONFIG; the variables of configuration
  keys are derived from the config struct (m1-001) and covered by the
  configuration-keys rule above.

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


# A configuration key read from the environment. Keys are named in full in
# code (`os.Getenv("GUMPTION_POSTGRES_DSN")`), so the set of these literals in
# non-test Go code is the set of environment keys the binary reads.
ENV_KEY = re.compile(r"\bGUMPTION_[A-Z0-9_]*[A-Z0-9]\b")


def env_keys_at(project: Path, base: str | None) -> set[str]:
    """GUMPTION_* keys in tracked non-test Go files, at base or (None) in the working tree."""
    tree = [base] if base else []
    result = contract_base.git(
        project, "grep", "-h", "-o", "-I", "-E", "GUMPTION_[A-Z0-9_]+", *tree,
        "--", "*.go", ":(exclude)*_test.go",
    )
    if result.returncode not in (0, 1):  # 1 = no match
        raise contract_base.BaseError(f"git grep failed: {result.stderr.strip()}")
    keys = set()
    for line in result.stdout.splitlines():
        keys.update(ENV_KEY.findall(line))
    return keys


# Pages that document the product for its users and operators.
DOCS_PAGES = (":(glob)README.md", ":(glob)docs/**/*.md")
# Records, not docs: every PR edits the bookkeeping, and a progress note that
# names a renamed key must not stand in for the page that documents it.
NOT_DOCS = tuple(
    f":(glob,exclude){path}"
    for path in ("docs/progress/**", "docs/evidence/**", "docs/decisions/**", "docs/adr/**",
                 "docs/harness/**", "docs/features/**")
)


def docs_lines(project: Path, base: str) -> str:
    """Added and removed lines of every changed user docs page."""
    result = contract_base.git(
        project, "diff", "-U0", "--no-renames", base, "--", *DOCS_PAGES, *NOT_DOCS
    )
    if result.returncode != 0:
        raise contract_base.BaseError(f"git diff against {base} failed: {result.stderr.strip()}")
    return "\n".join(
        line[1:] for line in result.stdout.splitlines()
        if line[:1] in "+-" and not line.startswith(("+++ ", "--- "))
    )


def env_key_drift(before: set[str], after: set[str], docs: str) -> list[str]:
    """One message per environment key added or removed without a docs line naming it."""
    mentioned = set(ENV_KEY.findall(docs))
    problems = []
    for key in sorted(before ^ after):
        if key not in mentioned:
            how = "added to" if key in after else "removed from"
            problems.append(
                f"configuration key {key} was {how} the Go code, but no changed line of a "
                "docs page (README.md, docs/) names it"
            )
    return problems


def check(project: Path, base_ref: str | None) -> int:
    try:
        base = contract_base.resolve(project, base_ref)
        changed = changed_files(project, base)
        keys = (env_keys_at(project, base), env_keys_at(project, None), docs_lines(project, base))
    except contract_base.BaseError as err:
        print(f"docs-drift: {err}", file=sys.stderr)
        return 2
    problems = drift(changed) + env_key_drift(*keys)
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
