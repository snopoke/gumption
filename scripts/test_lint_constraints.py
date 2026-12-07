"""Unit tests for scripts/lint_constraints.py."""

import contextlib
import io
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

import lint_constraints as lc
from lint_constraints import Config, ConstraintError

ROOT = Path(__file__).resolve().parent.parent
HOST = ("linux", "amd64")
PAIRS = [("darwin", "amd64"), ("darwin", "arm64"), ("linux", "386"), ("linux", "amd64"),
         ("linux", "arm64"), ("windows", "386"), ("windows", "amd64"), ("android", "arm64"),
         ("illumos", "amd64")]
RELEASE = frozenset(f"go1.{n}" for n in range(1, 28))


def plan(files, host_cgo=True):
    return lc.plan(files, PAIRS, HOST, host_cgo, RELEASE)


class BuildExpressionTest(unittest.TestCase):
    def test_reads_the_header_only(self):
        self.assertIsNone(lc.build_expression("package a\n"))
        self.assertEqual(lc.build_expression("//go:build prod\n\npackage a\n"), "prod")
        self.assertEqual(lc.build_expression("// Copyright.\n\n//go:build a && !b\n\npackage a\n"),
                         "a && !b")
        self.assertEqual(lc.build_expression("/* licence\n text */\n//go:build x\npackage a\n"), "x")
        self.assertIsNone(lc.build_expression("package a\n\n//go:build prod\n"))
        self.assertIsNone(lc.build_expression("// +build prod\n\npackage a\n"))

    def test_rejects_what_go_rejects(self):
        with self.assertRaises(ConstraintError):
            lc.build_expression("//go:build a\n//go:build b\npackage a\n")
        with self.assertRaises(ConstraintError):
            lc.build_expression("//go:build\npackage a\n")

    def test_expression_semantics(self):
        def holds(text, *tags):
            expr, _ = lc.parse_expression(text)
            return expr(lambda t: t in tags)

        self.assertTrue(holds("a || b && c", "a"))
        self.assertFalse(holds("(a || b) && c", "a"))
        self.assertTrue(holds("!a", ))
        self.assertTrue(holds("!(a && b)", "a"))
        self.assertFalse(holds("!!a"))
        self.assertTrue(holds("go1.21 && x", "go1.21", "x"))
        for bad in ("a &&", "(a", "a b", "&& a", "a | b", "a)", ""):
            with self.assertRaises(ConstraintError, msg=bad):
                expr, _ = lc.parse_expression(bad)
                expr(lambda t: True)


class NameConstraintTest(unittest.TestCase):
    def test_goos_and_goarch_suffixes(self):
        cases = {
            "a/x_windows.go": ("windows", None),
            "a/x_windows_test.go": ("windows", None),
            "a/x_darwin_arm64.go": ("darwin", "arm64"),
            "a/x_darwin_arm64_test.go": ("darwin", "arm64"),
            "a/x_arm64.go": (None, "arm64"),
            "a/windows.go": (None, None),
            "a/x_test.go": (None, None),
            "a/x_windows_extra.go": (None, None),
            "a/x_hurd.go": ("hurd", None),
        }
        for path, want in cases.items():
            self.assertEqual(lc.name_constraint(path), want, path)


class PlanTest(unittest.TestCase):
    def only(self, path, source="package a\n", host_cgo=True):
        result = plan({path: source}, host_cgo)
        self.assertEqual(result.unlintable, {})
        self.assertEqual(len(result.configs), 1)
        return next(iter(result.configs))

    def test_build_tag_on_the_host(self):
        self.assertEqual(self.only("a/x.go", "//go:build prod\n\npackage a\n"),
                         Config("linux", "amd64", True, ("prod",)))

    def test_fewest_tags(self):
        self.assertEqual(self.only("a/x.go", "//go:build (a && b) || c\npackage a\n").tags, ("c",))

    def test_other_goos_prefers_the_host_goarch_and_no_cgo(self):
        self.assertEqual(self.only("a/x_windows.go"), Config("windows", "amd64", False))
        self.assertEqual(self.only("a/x_darwin_arm64.go"), Config("darwin", "arm64", False))
        self.assertEqual(self.only("a/x.go", "//go:build !linux && !darwin\npackage a\n"),
                         Config("windows", "amd64", False))

    def test_implied_goos_and_unix(self):
        self.assertEqual(self.only("a/x.go", "//go:build unix && !linux\npackage a\n").goos, "darwin")
        # android satisfies linux, illumos satisfies solaris.
        self.assertEqual(self.only("a/x_solaris.go"), Config("illumos", "amd64", False))
        self.assertEqual(self.only("a/x.go", "//go:build linux && arm64 && !android\npackage a\n"),
                         Config("linux", "arm64", False))

    def test_cgo(self):
        self.assertFalse(self.only("a/x.go", "//go:build !cgo\npackage a\n").cgo)
        self.assertTrue(self.only("a/x.go", "//go:build cgo\npackage a\n", host_cgo=False).cgo)

    def test_release_tags(self):
        self.assertEqual(self.only("a/x.go", "//go:build go1.21 && prod\npackage a\n").tags,
                         ("prod",))
        result = plan({"a/x.go": "//go:build go1.99\npackage a\n"})
        self.assertIn("a/x.go", result.unlintable)

    def test_unlintable_files_are_named(self):
        result = plan({
            "a/both.go": "//go:build linux && windows\npackage a\n",
            "a/x_hurd.go": "package a\n",
            "a/x_windows.go": "//go:build linux\npackage a\n",
            "a/bad.go": "//go:build a &&\npackage a\n",
            "a/many.go": "//go:build " + " && ".join(f"t{i}" for i in range(9)) + "\npackage a\n",
            "a/ok.go": "//go:build prod\npackage a\n",
        })
        self.assertEqual(sorted(result.unlintable),
                         ["a/bad.go", "a/both.go", "a/many.go", "a/x_hurd.go", "a/x_windows.go"])
        self.assertEqual(sum(len(p) for p in result.configs.values()), 1)

    def test_ignore_is_never_set(self):
        result = plan({"a/gen.go": "//go:build ignore\n\npackage main\n",
                       "a/gen2.go": "//go:build ignore || generate\n\npackage main\n"})
        self.assertEqual(list(result.unlintable), ["a/gen.go"])
        self.assertIn("//go:build ignore", result.unlintable["a/gen.go"])
        self.assertEqual(next(iter(result.configs)).tags, ("generate",))
        result = plan({"a/x.go": "//go:build linux && windows && !ignore\npackage a\n"})
        self.assertIn("no GOOS/GOARCH", result.unlintable["a/x.go"])

    def test_files_sharing_a_configuration_are_grouped(self):
        result = plan({"a/x.go": "//go:build prod\npackage a\n",
                       "b/y.go": "//go:build prod\npackage b\n",
                       "c/z_windows.go": "package c\n"})
        self.assertEqual(sorted(map(sorted, result.configs.values())),
                         [["a/x.go", "b/y.go"], ["c/z_windows.go"]])

    def test_lint_command(self):
        cmd = lc.lint_command(Config("linux", "amd64", True, ("a", "b")),
                              ["x/y/a.go", "x/y/b.go", "z/c.go"], [])
        self.assertEqual(cmd, ["golangci-lint", "run", "--config", ".golangci.yml",
                               "--build-tags=a,b", "--", "./x/y", "./z"])


class RuleguardExemptionTest(unittest.TestCase):
    def test_reads_the_rules_setting_of_the_real_config(self):
        self.assertEqual(lc.ruleguard_rules(ROOT), {"tools/ruleguard/rules.go"})

    def test_rules_file_keeps_its_build_tag(self):
        source = (ROOT / "tools/ruleguard/rules.go").read_text()
        self.assertEqual(lc.build_expression(source), "ruleguard")


@unittest.skipUnless(shutil.which("go"), "needs the go tool")
class BuildPlanTest(unittest.TestCase):
    """build_plan and main() against a real throwaway module."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="gumption-lint-constraints-")
        self.root = Path(self.tmp.name)
        files = {
            "go.mod": "module example.com/m\n\ngo 1.21\n",
            # A commented-out setting exempts nothing.
            ".golangci.yml": ('version: "2"\n# rules: "${base-path}/b/both.go"\n'
                              "linters:\n  settings:\n    gocritic:\n      settings:\n"
                              '        ruleguard:\n          rules: "${base-path}/rules/r.go"\n'),
            "a/a.go": "package a\n",
            "a/b.go": "//go:build prod\n\npackage a\n",
            "a/c_windows_test.go": "package a\n",
            "b/both.go": "//go:build linux && windows\n\npackage b\n",
            "a/testdata/fixture.go": "package fixture\n",
            "nested/go.mod": "module example.com/nested\n\ngo 1.21\n",
            "nested/n.go": "package nested\n",
            "rules/r.go": "//go:build ruleguard\n\npackage rules\n",
        }
        for rel, text in files.items():
            (self.root / rel).parent.mkdir(parents=True, exist_ok=True)
            (self.root / rel).write_text(text)
        self.files = sorted(p for p in files if p.endswith(".go"))

    def tearDown(self):
        self.tmp.cleanup()

    def test_plans_and_names_what_it_cannot_lint(self):
        result, exempt = lc.build_plan(self.root, self.files)
        self.assertEqual(exempt, {"rules/r.go"})
        self.assertEqual(sorted(result.unlintable), ["b/both.go", "nested/n.go"])
        self.assertIn("go list", result.unlintable["nested/n.go"])
        (goos, goarch), cgo, _ = lc.go_env(self.root)
        planned = {p: c for c, paths in result.configs.items() for p in paths}
        self.assertEqual(planned, {
            "a/b.go": Config(goos, goarch, cgo, ("prod",)),
            "a/c_windows_test.go": Config("windows", goarch, False),
            # ./... skips testdata/, but naming the directory loads it.
            "a/testdata/fixture.go": Config(goos, goarch, cgo),
        })

    def test_main_fails_naming_the_file(self):
        err = io.StringIO()
        cwd = os.getcwd()
        os.chdir(self.root)
        try:
            with contextlib.redirect_stderr(err), contextlib.redirect_stdout(io.StringIO()):
                status = lc.main(["b/both.go", "a/a.go", "rules/r.go"])
        finally:
            os.chdir(cwd)
        self.assertEqual(status, 1)
        self.assertIn("cannot lint b/both.go", err.getvalue())

    def run_main_with_stub_lint(self, script):
        """main() on a tagged file, with golangci-lint replaced by `script`."""
        bin_dir = self.root / "stub-bin"
        bin_dir.mkdir()
        stub = bin_dir / "golangci-lint"
        stub.write_text("#!/bin/sh\n" + script)
        stub.chmod(0o755)
        cwd, path = os.getcwd(), os.environ["PATH"]
        os.chdir(self.root)
        os.environ["PATH"] = f"{bin_dir}{os.pathsep}{path}"
        try:
            with contextlib.redirect_stdout(io.StringIO()) as out:
                status = lc.main(["a/a.go", "a/b.go"])
        finally:
            os.chdir(cwd)
            os.environ["PATH"] = path
        return status, out.getvalue()

    def test_main_fails_on_a_finding(self):
        status, out = self.run_main_with_stub_lint(
            'echo "a/b.go:3:1: unchecked (errcheck)"; exit 1\n')
        self.assertEqual(status, 1)
        self.assertIn("unchecked (errcheck)", out)

    def test_main_fails_on_a_warning_even_with_exit_0(self):
        status, _ = self.run_main_with_stub_lint('echo "level=warning msg=x"; exit 0\n')
        self.assertEqual(status, 1)

    def test_main_passes_when_lint_is_clean(self):
        status, out = self.run_main_with_stub_lint('echo "0 issues."; exit 0\n')
        self.assertEqual(status, 0)
        self.assertIn("1 behind build constraints", out)

    def test_main_passes_when_everything_builds_by_default(self):
        cwd = os.getcwd()
        os.chdir(self.root)
        try:
            with contextlib.redirect_stdout(io.StringIO()) as out:
                status = lc.main(["a/a.go", "rules/r.go"])
        finally:
            os.chdir(cwd)
        self.assertEqual(status, 0)
        self.assertIn("1 ruleguard rules file(s) exempt", out.getvalue())


if __name__ == "__main__":
    unittest.main()
