#!/usr/bin/env python3
"""Prove the contract checks still fail when they should.

The same idea as the lint and secrets canaries: a check that silently stops
finding anything (oasdiff missing a flag, a config file that switches it off,
a rule that no longer matches) would stay green forever. Each canary builds a
throwaway git repository outside the project, commits a base, makes one
change in the working tree, and runs the real check (scripts/api_breaking.py
or scripts/docs_drift.py) with that commit as the base.

API canaries start from the project's own api/openapi.yaml plus a synthetic
versioned endpoint (the spec has no /api/v1 resource yet), so they also prove
the real spec still parses. Each breaking change must fail; the controls (no
change, an additive change, a change to an unversioned path) must pass, so a
canary fails for the right reason.

Docs-drift canaries change one contract file of each rule in RULES, without
and then with its docs page, and rename a GUMPTION_* environment key in Go
code, without and then with a docs line naming the new key.

Run by `just contract-canaries` (part of `just check`).
"""
from __future__ import annotations

import io
import subprocess
import sys
import tempfile
from collections.abc import Callable
from contextlib import redirect_stderr, redirect_stdout
from dataclasses import dataclass
from pathlib import Path

import api_breaking
import contract_base
import docs_drift

ROOT = contract_base.ROOT

# Added under `paths:` of the project's spec to form the API canaries' base.
CANARY_PATHS = """\
  /api/v1/canaries:
    get:
      operationId: listCanaries
      x-permission: public
      security: []
      parameters:
        - name: colour
          in: query
          required: false
          schema:
            type: string
      responses:
        "200":
          description: Canaries.
          content:
            application/json:
              schema:
                type: object
                required: [items]
                properties:
                  items:
                    type: array
                    items:
                      type: string
  /ingest/v1/canaries:
    post:
      operationId: postCanary
      x-permission: public
      security: []
      responses:
        "202":
          description: Accepted.
  /canary-probe:
    get:
      operationId: getCanaryProbe
      x-permission: public
      security: []
      responses:
        "200":
          description: Alive.
"""


@dataclass(frozen=True)
class Case:
    name: str
    want: int  # the check's exit code: 1 = fails, 0 = passes
    edit: Callable[[str], str]


def replace(old: str, new: str) -> Callable[[str], str]:
    def edit(spec: str) -> str:
        if old not in spec:
            raise SystemExit(f"contract-canaries: {old!r} is not in the canary spec")
        return spec.replace(old, new, 1)

    return edit


API_CASES = (
    Case("versioned endpoint removed", 1, replace(CANARY_PATHS.split("  /ingest/v1/canaries:")[0], "")),
    Case("ingest endpoint removed", 1, replace("  /ingest/v1/canaries:\n    post:", "  /ingest/v1/other:\n    post:")),
    Case("optional parameter made required", 1, replace("required: false", "required: true")),
    Case("response property removed", 1, replace("required: [items]\n", "")),
    Case("control: no change", 0, lambda spec: spec),
    Case(
        "control: optional parameter added",
        0,
        replace(
            "      parameters:\n",
            "      parameters:\n        - name: size\n          in: query\n          schema:\n            type: integer\n",
        ),
    ),
    Case("control: unversioned path removed", 0, replace("  /canary-probe:\n", "  /canary-probe-moved:\n")),
)

# (name, contract file, docs file): the check must fail when only the
# contract file changes and pass when its docs file changes with it.
DRIFT_CASES = (
    ("API contract", "api/openapi.yaml", "docs/api/conventions.md"),
    ("event schema", "schema/event.v1.json", "docs/protocol/event-v1.md"),
    ("plugin configuration schema", "plugins/notifier/slack/config.go", "docs/plugins/notifier/slack.md"),
    ("plugin configuration schema (other port)", "plugins/brokerprobe/redis/config_schema.go",
     "docs/plugins/brokerprobe/redis.md"),
    ("configuration keys", "internal/platform/config.go", "docs/configuration.md"),
    ("configuration keys (package)", "internal/platform/config/load.go", "docs/configuration.md"),
)


class Repo:
    """A throwaway git repository with one base commit."""

    def __init__(self, root: Path, files: dict[str, str]) -> None:
        self.root = root
        self.git = ["git", "-C", str(root), "-c", "user.name=canary", "-c", "user.email=canary@example.invalid"]
        subprocess.run([*self.git, "init", "-q"], check=True)
        for path, text in files.items():
            self.write(path, text)
        subprocess.run([*self.git, "add", "-A"], check=True)
        subprocess.run([*self.git, "commit", "-q", "-m", "base"], check=True)

    def write(self, path: str, text: str) -> None:
        target = self.root / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(text, encoding="utf-8")


def quietly(check: Callable[[], int]) -> tuple[int, str]:
    out = io.StringIO()
    with redirect_stdout(out), redirect_stderr(out):
        code = check()
    return code, out.getvalue()


def canary_spec(project: Path) -> str:
    spec = (project / api_breaking.SPEC).read_text(encoding="utf-8")
    if "\npaths:\n" not in spec:
        raise SystemExit("contract-canaries: no top-level `paths:` in the project's spec")
    return spec.replace("\npaths:\n", "\npaths:\n" + CANARY_PATHS, 1)


def api_canaries(project: Path) -> list[str]:
    base = canary_spec(project)
    failures = []
    for case in API_CASES:
        with tempfile.TemporaryDirectory(prefix="gumption-api-canary-") as tmp:
            repo = Repo(Path(tmp), {api_breaking.SPEC: base})
            repo.write(api_breaking.SPEC, case.edit(base))
            code, output = quietly(lambda: api_breaking.check(repo.root, "HEAD"))
        if code != case.want:
            failures.append(f"api-breaking, {case.name}: exit {code}, want {case.want}\n{output}")
    return failures


def drift_canaries() -> list[str]:
    failures = []
    for name, contract, doc in DRIFT_CASES:
        for with_docs, want in ((False, 1), (True, 0)):
            with tempfile.TemporaryDirectory(prefix="gumption-drift-canary-") as tmp:
                repo = Repo(Path(tmp), {contract: "base\n", doc: "base\n", "README.md": "base\n"})
                repo.write(contract, "changed\n")
                repo.write("README.md", "changed\n")
                if with_docs:
                    repo.write(doc, "changed\n")
                code, output = quietly(lambda: docs_drift.check(repo.root, "HEAD"))
            if code != want:
                label = "with" if with_docs else "without"
                failures.append(f"docs-drift, {name} {label} {doc}: exit {code}, want {want}\n{output}")
    return failures


ENV_GO = 'package main\n\nimport "os"\n\nvar key = os.Getenv("{key}")\n'


def env_key_canaries() -> list[str]:
    """An environment key renamed in Go code needs a docs line naming it."""
    failures = []
    for with_docs, want in ((False, 1), (True, 0)):
        with tempfile.TemporaryDirectory(prefix="gumption-drift-canary-") as tmp:
            repo = Repo(Path(tmp), {
                "cmd/gumption/main.go": ENV_GO.format(key="GUMPTION_CANARY_DSN"),
                "docs/canary.md": "Set `GUMPTION_CANARY_DSN`.\n",
                "claude-progress.md": "log\n",
            })
            repo.write("cmd/gumption/main.go", ENV_GO.format(key="GUMPTION_CANARY_URL"))
            # The progress log names both keys; only a docs page may count.
            repo.write("claude-progress.md", "Renamed GUMPTION_CANARY_DSN to GUMPTION_CANARY_URL.\n")
            if with_docs:
                repo.write("docs/canary.md", "Set `GUMPTION_CANARY_URL`.\n")
            code, output = quietly(lambda: docs_drift.check(repo.root, "HEAD"))
        if code != want:
            label = "with" if with_docs else "without"
            failures.append(f"docs-drift, environment key renamed {label} docs: exit {code}, want {want}\n{output}")
    return failures


def main(project: Path = ROOT) -> int:
    failures = api_canaries(project) + drift_canaries() + env_key_canaries()
    for failure in failures:
        print(f"contract-canaries: {failure}", file=sys.stderr)
    if failures:
        return 1
    total = len(API_CASES) + 2 * len(DRIFT_CASES) + 2
    print(f"contract-canaries: {total} cases behaved as expected (breaking changes and undocumented contract changes fail).")
    return 0


if __name__ == "__main__":
    sys.exit(main())
