"""Tests for scripts/canaries.py (the M0 exit gate's canary runner).

The canaries themselves run the real gates and take minutes each, so they
run in `just canaries`, not here. These tests cover the parts that decide a
canary's verdict and build its clone.
"""
from __future__ import annotations

import io
import subprocess
import tempfile
import unittest
from contextlib import redirect_stderr
from pathlib import Path

import canaries
from canaries import CANARIES, GATES, Canary, clone, go_long_file, go_long_func, judge

GIT = ("git", *canaries.GIT_ID)


def canary(recipe: str = "lint", message: str = "funlen") -> Canary:
    return Canary("c", "9", "check", recipe, message, lambda root: None)


class JudgeTest(unittest.TestCase):
    def test_passing_gate_fails_the_canary(self) -> None:
        ok, detail = judge(canary(), 0, "")
        self.assertFalse(ok)
        self.assertIn("did not fire", detail)

    def test_expected_recipe_and_message(self) -> None:
        out = "x.go:3: funlen ...\nerror: recipe `lint` failed on line 72 with exit code 1\n"
        self.assertEqual(judge(canary(), 1, out)[0], True)

    def test_old_just_spelling(self) -> None:
        out = "funlen\nerror: Recipe `lint` failed on line 72 with exit code 1\n"
        self.assertTrue(judge(canary(), 1, out)[0])

    def test_wrong_recipe_fails_the_canary(self) -> None:
        # The gate failed, but earlier and for another reason: not proof.
        out = "funlen\nerror: recipe `gen-check` failed with exit code 1\n"
        ok, detail = judge(canary(), 1, out)
        self.assertFalse(ok)
        self.assertIn("gen-check", detail)

    def test_no_recipe_line_fails_the_canary(self) -> None:
        ok, detail = judge(canary(), 127, "just: command not found\n")
        self.assertFalse(ok)
        self.assertIn("none", detail)

    def test_wrong_message_fails_the_canary(self) -> None:
        out = "errcheck\nerror: recipe `lint` failed with exit code 1\n"
        ok, detail = judge(canary(), 1, out)
        self.assertFalse(ok)
        self.assertIn("funlen", detail)

    def test_clean_gitleaks_output_is_not_a_secrets_finding(self) -> None:
        # gitleaks prints "no leaks found" on a clean run; a secrets recipe
        # that failed for another reason must not pass the canary.
        secrets = next(c for c in CANARIES if c.name == "secrets")
        clean = "INF no leaks found\nerror: recipe `secrets` failed with exit code 1\n"
        self.assertFalse(judge(secrets, 1, clean)[0])
        leak = "WRN leaks found: 1\nerror: recipe `secrets` failed with exit code 1\n"
        self.assertTrue(judge(secrets, 1, leak)[0])

    def test_recipe_name_is_not_a_prefix_match(self) -> None:
        out = "max-lines\nerror: recipe `web-lint-canaries` failed with exit code 1\n"
        self.assertFalse(judge(canary("web-lint", "max-lines"), 1, out)[0])


class CatalogueTest(unittest.TestCase):
    def test_names_unique_and_gates_known(self) -> None:
        names = [c.name for c in CANARIES]
        self.assertEqual(len(names), len(set(names)))
        for c in CANARIES:
            self.assertIn(c.gate, GATES, c.name)

    def test_every_guardrail_of_the_gate_has_a_canary(self) -> None:
        # feature m0-012: lint, size limit, import rule, generated-code
        # drift, permission test, docs drift, oasdiff, coverage floor.
        recipes = {c.recipe for c in CANARIES}
        for recipe in ("lint", "web-lint", "arch", "gen-check", "test", "docs-drift",
                       "api-breaking", "coverage", "secrets", "fmt-check", "web-typecheck"):
            self.assertIn(recipe, recipes)

    def test_size_canaries_are_one_over_the_limit(self) -> None:
        self.assertEqual(len(go_long_file(501).splitlines()), 501)
        lines = go_long_func(81).splitlines()
        # funlen counts the body: the lines between the braces.
        start = next(i for i, line in enumerate(lines) if line.startswith("func "))
        self.assertEqual(lines[-1], "}")
        self.assertEqual(len(lines) - start - 2, 81)

    def test_unknown_only_name_is_rejected(self) -> None:
        with redirect_stderr(io.StringIO()) as err:
            self.assertEqual(canaries.main(["--only", "no-such-canary"]), 2)
        self.assertIn("no-such-canary", err.getvalue())


class VacuousTest(unittest.TestCase):
    def test_message_in_clean_output_is_reported(self) -> None:
        c = Canary("c", "8", "check", "secrets", r"leaks found", lambda root: None)
        self.assertEqual(canaries.vacuous("check", "INF no leaks found\n", (c,)), ["c"])
        self.assertEqual(canaries.vacuous("coverage", "INF no leaks found\n", (c,)), [])

    def test_no_canary_message_matches_a_clean_secrets_run(self) -> None:
        # The secrets canary runs in `just check` (D-012), whose clean output
        # includes gitleaks' "no leaks found".
        self.assertEqual(canaries.vacuous("check", "INF 12 commits scanned.\nINF no leaks found\n"), [])

    def test_contract_and_secrets_canaries_run_in_just_check(self) -> None:
        by_name = {c.name: c for c in CANARIES}
        for name in ("docs-drift", "oasdiff", "secrets"):
            self.assertEqual(by_name[name].gate, "check", name)
        self.assertIn("BASE_SHA={base}", GATES["check"])


class CloneTest(unittest.TestCase):
    def test_clone_mirrors_the_working_tree(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            project, dest = Path(tmp, "project"), Path(tmp, "clone")
            project.mkdir()
            subprocess.run([*GIT, "-C", str(project), "init", "-q"], check=True)
            for name in ("kept", "edited", "deleted"):
                (project / name).write_text(f"{name}\n")
            (project / ".gitignore").write_text("ignored\n")
            subprocess.run([*GIT, "-C", str(project), "add", "-A"], check=True)
            subprocess.run([*GIT, "-C", str(project), "commit", "-qm", "base"], check=True)
            (project / "edited").write_text("changed on disk\n")
            (project / "deleted").unlink()
            (project / "untracked").write_text("new\n")
            (project / "ignored").write_text("not copied\n")

            head = clone(project, dest)

            self.assertEqual((dest / "kept").read_text(), "kept\n")
            self.assertEqual((dest / "edited").read_text(), "changed on disk\n")
            self.assertFalse((dest / "deleted").exists())
            self.assertEqual((dest / "untracked").read_text(), "new\n")
            self.assertFalse((dest / "ignored").exists())
            # The working tree is committed, so a canary's base is clean.
            status = subprocess.run(["git", "-C", str(dest), "status", "--porcelain"],
                                    capture_output=True, text=True, check=True).stdout
            self.assertEqual(status, "")
            log = subprocess.run(["git", "-C", str(dest), "log", "--format=%s", head],
                                 capture_output=True, text=True, check=True).stdout.split()
            self.assertEqual(log[0], "working")
            # The project itself is untouched.
            self.assertEqual((project / "edited").read_text(), "changed on disk\n")
            self.assertTrue((project / "untracked").exists())


class MutationTest(unittest.TestCase):
    def test_edit_fails_loudly_when_the_anchor_is_gone(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            Path(tmp, "f").write_text("abc\n")
            with self.assertRaises(canaries.CanaryError):
                canaries.edit("f", "xyz", "q")(Path(tmp))

    def test_mutations_apply_to_this_project(self) -> None:
        # Each canary's anchors still exist (an edit whose text moved would
        # only show up minutes into `just canaries`).
        with tempfile.TemporaryDirectory() as tmp:
            for c in CANARIES:
                repo = Path(tmp, c.name)
                for rel in ("api/openapi.yaml", "docs/api/conventions.md"):
                    (repo / rel).parent.mkdir(parents=True, exist_ok=True)
                    (repo / rel).write_bytes((canaries.ROOT / rel).read_bytes())
                gen = repo / "internal/api/gen"
                gen.mkdir(parents=True)
                for f in (canaries.ROOT / "internal/api/gen").glob("*.go"):
                    (gen / f.name).write_bytes(f.read_bytes())
                if c.setup:
                    c.setup(repo)
                c.mutate(repo)


if __name__ == "__main__":
    unittest.main()
