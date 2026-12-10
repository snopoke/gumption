"""Tests for the contract checks: scripts/contract_base.py, api_breaking.py,
docs_drift.py and contract_canaries.py (run by `just harness`; the oasdiff
tests need oasdiff from mise.toml)."""
from __future__ import annotations

import io
import os
import shutil
import subprocess
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest import mock

import api_breaking
import contract_base
import contract_canaries
import docs_drift

HAS_OASDIFF = shutil.which("oasdiff") is not None

SPEC_V1 = """\
openapi: 3.1.0
info: {title: t, version: 0.1.0}
paths:
  /api/v1/things:
    get:
      operationId: listThings
      responses:
        "200": {description: ok}
  /healthz:
    get:
      operationId: getHealthz
      responses:
        "200": {description: ok}
"""

SPEC_WITHOUT_THINGS = """\
openapi: 3.1.0
info: {title: t, version: 0.1.0}
paths:
  /healthz:
    get:
      operationId: getHealthz
      responses:
        "200": {description: ok}
"""


def quiet(check):
    out = io.StringIO()
    with redirect_stdout(out), redirect_stderr(out):
        return check(), out.getvalue()


class TempRepo(unittest.TestCase):
    """A git repository per test, with helpers to commit and edit files."""

    def setUp(self) -> None:
        tmp = tempfile.TemporaryDirectory(prefix="gumption-contract-test-")
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.git("init", "-q", "-b", "main")
        env = mock.patch.dict(os.environ, {"BASE_SHA": ""})
        env.start()
        self.addCleanup(env.stop)

    def git(self, *args: str) -> str:
        return subprocess.run(
            ["git", "-C", str(self.root), "-c", "user.name=t", "-c", "user.email=t@example.invalid", *args],
            check=True, capture_output=True, text=True,
        ).stdout.strip()

    def write(self, path: str, text: str) -> None:
        target = self.root / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(text, encoding="utf-8")

    def commit(self, files: dict[str, str]) -> str:
        for path, text in files.items():
            self.write(path, text)
        self.git("add", "-A")
        self.git("commit", "-q", "--allow-empty", "-m", "c")
        return self.git("rev-parse", "HEAD")


class ResolveBase(TempRepo):
    def test_explicit_ref(self):
        sha = self.commit({"a": "1"})
        self.assertEqual(contract_base.resolve(self.root, "HEAD"), sha)

    def test_env_base_sha(self):
        sha = self.commit({"a": "1"})
        self.commit({"a": "2"})
        with mock.patch.dict(os.environ, {"BASE_SHA": sha}):
            self.assertEqual(contract_base.resolve(self.root, None), sha)

    def test_argument_beats_env(self):
        first = self.commit({"a": "1"})
        second = self.commit({"a": "2"})
        with mock.patch.dict(os.environ, {"BASE_SHA": first}):
            self.assertEqual(contract_base.resolve(self.root, "HEAD"), second)

    def test_merge_base_with_origin_main(self):
        fork = self.commit({"a": "1"})
        self.git("update-ref", "refs/remotes/origin/main", fork)
        self.git("checkout", "-q", "-b", "feature")
        self.commit({"a": "2"})
        self.git("checkout", "-q", "main")
        self.commit({"b": "main moved on"})
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.git("checkout", "-q", "feature")
        self.assertEqual(contract_base.resolve(self.root, None), fork)

    def test_no_origin_main_is_an_error(self):
        self.commit({"a": "1"})
        with self.assertRaisesRegex(contract_base.BaseError, "no base"):
            contract_base.resolve(self.root, None)

    def test_unknown_ref_is_an_error(self):
        self.commit({"a": "1"})
        with self.assertRaisesRegex(contract_base.BaseError, "not a commit"):
            contract_base.resolve(self.root, "no-such-ref")

    def test_null_sha_is_an_error(self):
        self.commit({"a": "1"})
        with self.assertRaisesRegex(contract_base.BaseError, "null commit"):
            contract_base.resolve(self.root, "0" * 40)

    def test_file_at(self):
        sha = self.commit({"dir/a": "one"})
        self.assertEqual(contract_base.file_at(self.root, sha, "dir/a"), b"one")
        self.assertIsNone(contract_base.file_at(self.root, sha, "dir/missing"))


class Rules(unittest.TestCase):
    def needs(self, path: str) -> list[tuple[str, ...]]:
        return [docs for rule in docs_drift.RULES if (docs := rule.required(path)) is not None]

    def test_contract_paths(self):
        self.assertEqual(self.needs("api/openapi.yaml"), [("docs/api/",)])
        self.assertEqual(self.needs("schema/event.v2.json"), [("docs/protocol/event-v2.md",)])
        self.assertEqual(self.needs("plugins/notifier/slack/config.go"), [("docs/plugins/notifier/slack.md",)])
        self.assertEqual(self.needs("plugins/notifier/slack/config_schema.go"), [("docs/plugins/notifier/slack.md",)])
        self.assertEqual(
            self.needs("plugins/brokerprobe/redis/config.go"), [("docs/plugins/brokerprobe/redis.md",)]
        )
        self.assertEqual(self.needs("internal/platform/config.go"), [("docs/configuration.md",)])
        self.assertEqual(self.needs("internal/platform/config_env.go"), [("docs/configuration.md",)])
        self.assertEqual(self.needs("internal/platform/config/sub/load.go"), [("docs/configuration.md",)])

    def test_non_contract_paths(self):
        for path in (
            "api/oapi-codegen.yaml",
            "schema/fixtures/event.v1.json",
            "schema/postgres/00001_init.sql",
            "plugins/notifier/slack/slack.go",
            "plugins/notifier/slack/config_test.go",
            "plugins/notifier/slack/sub/config.go",
            "internal/platform/config_test.go",
            "internal/platform/config/load_test.go",
            "internal/platform/port.go",
            "internal/notify/config.go",
        ):
            with self.subTest(path=path):
                self.assertEqual(self.needs(path), [])

    def test_drift_messages(self):
        self.assertEqual(docs_drift.drift({"api/openapi.yaml", "docs/api/conventions.md"}), [])
        self.assertEqual(docs_drift.drift({"api/openapi.yaml", "docs/api/sub/page.md"}), [])
        self.assertEqual(
            docs_drift.drift({"api/openapi.yaml", "docs/apix.md", "README.md"}),
            ["api/openapi.yaml (API contract) changed, but docs/api/* did not"],
        )
        self.assertEqual(
            docs_drift.drift({"plugins/notifier/slack/config.go", "docs/plugins/notifier/email.md"}),
            ["plugins/notifier/slack/config.go (plugin configuration schema) changed, "
             "but docs/plugins/notifier/slack.md did not"],
        )


class DocsDrift(TempRepo):
    def test_contract_without_docs_fails(self):
        self.commit({"api/openapi.yaml": "a", "docs/api/conventions.md": "a"})
        self.write("api/openapi.yaml", "b")
        code, output = quiet(lambda: docs_drift.check(self.root, "HEAD"))
        self.assertEqual(code, 1)
        self.assertIn("api/openapi.yaml (API contract) changed", output)

    def test_contract_with_docs_passes(self):
        self.commit({"api/openapi.yaml": "a", "docs/api/conventions.md": "a"})
        self.write("api/openapi.yaml", "b")
        self.write("docs/api/conventions.md", "b")
        self.assertEqual(quiet(lambda: docs_drift.check(self.root, "HEAD"))[0], 0)

    def test_committed_changes_since_base_count(self):
        base = self.commit({"api/openapi.yaml": "a", "docs/api/conventions.md": "a"})
        self.commit({"api/openapi.yaml": "b"})
        self.assertEqual(quiet(lambda: docs_drift.check(self.root, base))[0], 1)
        self.commit({"docs/api/conventions.md": "b"})
        self.assertEqual(quiet(lambda: docs_drift.check(self.root, base))[0], 0)

    def test_deleting_the_docs_page_counts(self):
        self.commit({"internal/platform/config.go": "a", "docs/configuration.md": "a"})
        self.write("internal/platform/config.go", "b")
        (self.root / "docs/configuration.md").unlink()
        self.assertEqual(quiet(lambda: docs_drift.check(self.root, "HEAD"))[0], 0)

    def test_rename_needs_docs(self):
        self.commit({"plugins/notifier/slack/config.go": "package slack\n" * 20})
        self.git("mv", "plugins/notifier/slack/config.go", "plugins/notifier/slack/settings.go")
        code, output = quiet(lambda: docs_drift.check(self.root, "HEAD"))
        self.assertEqual(code, 1)
        self.assertIn("docs/plugins/notifier/slack.md", output)

    GO = 'package main\n\nimport "os"\n\nvar dsn = os.Getenv("{key}")\n'

    def test_renamed_env_key_without_docs_fails(self):
        self.commit({"cmd/x/main.go": self.GO.format(key="GUMPTION_OLD_KEY"),
                     "docs/x.md": "Set `GUMPTION_OLD_KEY`.\n"})
        self.write("cmd/x/main.go", self.GO.format(key="GUMPTION_NEW_KEY"))
        code, output = quiet(lambda: docs_drift.check(self.root, "HEAD"))
        self.assertEqual(code, 1)
        self.assertIn("GUMPTION_NEW_KEY was added", output)
        self.assertIn("GUMPTION_OLD_KEY was removed", output)
        self.write("docs/x.md", "Set `GUMPTION_NEW_KEY`.\n")
        self.assertEqual(quiet(lambda: docs_drift.check(self.root, "HEAD"))[0], 0)

    def test_bookkeeping_does_not_cover_a_key(self):
        records = ("claude-progress.md", "session-handoff.md", "DECISIONS.md", "cmd/x/AGENTS.md",
                   "docs/progress/2026-12.md", "docs/evidence/m0-010/verification.md",
                   "docs/decisions/archive.md", "docs/adr/0009-x.md", "docs/harness/README.md")
        self.commit({"cmd/x/main.go": self.GO.format(key="GUMPTION_OLD_KEY"),
                     **{path: "x\n" for path in records}})
        self.write("cmd/x/main.go", self.GO.format(key="GUMPTION_NEW_KEY"))
        for path in records:
            self.write(path, "Renamed GUMPTION_OLD_KEY to GUMPTION_NEW_KEY.\n")
        self.assertEqual(quiet(lambda: docs_drift.check(self.root, "HEAD"))[0], 1)
        self.write("README.md", "Set GUMPTION_NEW_KEY (was GUMPTION_OLD_KEY).\n")
        self.git("add", "-N", "README.md")
        self.assertEqual(quiet(lambda: docs_drift.check(self.root, "HEAD"))[0], 0)

    def test_unrelated_docs_change_does_not_cover_a_key(self):
        self.commit({"cmd/x/main.go": "package main\n", "docs/x.md": "a\n"})
        self.write("cmd/x/main.go", self.GO.format(key="GUMPTION_NEW_KEY"))
        self.write("docs/x.md", "b\n")
        self.assertEqual(quiet(lambda: docs_drift.check(self.root, "HEAD"))[0], 1)

    def test_moving_an_env_key_needs_no_docs(self):
        self.commit({"cmd/x/main.go": self.GO.format(key="GUMPTION_KEY")})
        (self.root / "cmd/x/main.go").unlink()
        self.write("cmd/y/load.go", self.GO.format(key="GUMPTION_KEY") + "// GUMPTION_KEY again\n")
        self.git("add", "-A")
        self.assertEqual(quiet(lambda: docs_drift.check(self.root, "HEAD"))[0], 0)

    def test_env_keys_in_tests_and_non_go_files_are_ignored(self):
        self.commit({"README.md": "x\n"})
        self.write("cmd/x/main_test.go", self.GO.format(key="GUMPTION_TEST_ONLY"))
        self.write("scripts/x.py", 'KEY = "GUMPTION_SCRIPT"\n')
        self.git("add", "-A")
        self.assertEqual(quiet(lambda: docs_drift.check(self.root, "HEAD"))[0], 0)

    def test_env_key_drift_messages(self):
        self.assertEqual(docs_drift.env_key_drift({"GUMPTION_A"}, {"GUMPTION_A"}, ""), [])
        self.assertEqual(docs_drift.env_key_drift(set(), {"GUMPTION_A"}, "GUMPTION_A is new"), [])
        self.assertEqual(len(docs_drift.env_key_drift(set(), {"GUMPTION_A"}, "GUMPTION_AB")), 1)

    def test_no_base_is_an_error_not_a_pass(self):
        self.commit({"a": "1"})
        self.assertEqual(quiet(lambda: docs_drift.check(self.root, None))[0], 2)


@unittest.skipUnless(HAS_OASDIFF, "oasdiff is not on PATH (mise install)")
class ApiBreaking(TempRepo):
    def test_removed_versioned_endpoint_fails(self):
        self.commit({api_breaking.SPEC: SPEC_V1})
        self.write(api_breaking.SPEC, SPEC_WITHOUT_THINGS)
        code, output = quiet(lambda: api_breaking.check(self.root, "HEAD"))
        self.assertEqual(code, 1)
        self.assertIn("/api/v1/things", output)

    def test_unchanged_passes(self):
        self.commit({api_breaking.SPEC: SPEC_V1})
        self.assertEqual(quiet(lambda: api_breaking.check(self.root, "HEAD"))[0], 0)

    def test_unversioned_path_is_not_covered(self):
        self.commit({api_breaking.SPEC: SPEC_V1})
        self.write(api_breaking.SPEC, SPEC_V1.replace("/healthz", "/livez"))
        self.assertEqual(quiet(lambda: api_breaking.check(self.root, "HEAD"))[0], 0)

    def test_new_spec_has_nothing_to_compare(self):
        self.commit({"README.md": "x"})
        self.write(api_breaking.SPEC, SPEC_V1)
        self.assertEqual(quiet(lambda: api_breaking.check(self.root, "HEAD"))[0], 0)

    def test_deleted_spec_fails(self):
        self.commit({api_breaking.SPEC: SPEC_V1})
        (self.root / api_breaking.SPEC).unlink()
        self.assertEqual(quiet(lambda: api_breaking.check(self.root, "HEAD"))[0], 1)

    def test_invalid_spec_fails(self):
        self.commit({api_breaking.SPEC: SPEC_V1})
        self.write(api_breaking.SPEC, "paths: [unclosed\n")
        self.assertEqual(quiet(lambda: api_breaking.check(self.root, "HEAD"))[0], 1)

    def test_oasdiff_config_cannot_switch_it_off(self):
        # Both a config file next to the spec and $OASDIFF_CONFIG are ignored.
        weak = "match-path: ^/nothing\nfail-on: \"\"\n"
        self.commit({api_breaking.SPEC: SPEC_V1, ".oasdiff.yaml": weak, "api/.oasdiff.yaml": weak})
        self.write(api_breaking.SPEC, SPEC_WITHOUT_THINGS)
        with mock.patch.dict(os.environ, {"OASDIFF_CONFIG": str(self.root / ".oasdiff.yaml")}):
            cwd = os.getcwd()
            os.chdir(self.root)
            try:
                code = quiet(lambda: api_breaking.check(self.root, "HEAD"))[0]
            finally:
                os.chdir(cwd)
        self.assertEqual(code, 1)


@unittest.skipUnless(HAS_OASDIFF, "oasdiff is not on PATH (mise install)")
class Canaries(unittest.TestCase):
    def test_pass_on_the_project(self):
        self.assertEqual(quiet(contract_canaries.main)[0], 0)

    def test_fail_when_oasdiff_does_not_fail(self):
        flags = tuple(f for f in api_breaking.OASDIFF_FLAGS if f not in ("--fail-on", "ERR"))
        with mock.patch.object(api_breaking, "OASDIFF_FLAGS", flags):
            code, output = quiet(contract_canaries.main)
        self.assertEqual(code, 1)
        self.assertIn("versioned endpoint removed", output)

    def test_fail_when_the_path_filter_misses_versioned_paths(self):
        flags = tuple("^/api/v1/nothing$" if f == api_breaking.VERSIONED_PATHS else f
                      for f in api_breaking.OASDIFF_FLAGS)
        with mock.patch.object(api_breaking, "OASDIFF_FLAGS", flags):
            code, output = quiet(contract_canaries.main)
        self.assertEqual(code, 1)
        self.assertIn("ingest endpoint removed", output)

    def test_fail_when_env_keys_are_not_checked(self):
        with mock.patch.object(docs_drift, "env_key_drift", lambda *_: []):
            code, output = quiet(contract_canaries.main)
        self.assertEqual(code, 1)
        self.assertIn("environment key renamed", output)

    def test_fail_when_a_drift_rule_is_dropped(self):
        rules = tuple(r for r in docs_drift.RULES if r.name != "configuration keys")
        with mock.patch.object(docs_drift, "RULES", rules):
            code, output = quiet(contract_canaries.main)
        self.assertEqual(code, 1)
        self.assertIn("configuration keys", output)


if __name__ == "__main__":
    unittest.main()
