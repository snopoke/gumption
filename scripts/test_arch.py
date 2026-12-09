"""Unit tests for scripts/arch.py.

The end-to-end runs (go-arch-lint on copies of the project with packages
behind build constraints) are in `just arch-canaries` (CONSTRAINT_CASES).
"""

import os
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import arch
from lint_constraints import Config


class ExcludedAllTest(unittest.TestCase):
    def test_only_a_constraint_error_with_no_files(self):
        err = {"Err": "build constraints exclude all Go files in /x"}
        self.assertTrue(arch.excluded_all({"Error": err, "IgnoredGoFiles": ["a.go"]}))
        self.assertFalse(arch.excluded_all({"Error": err, "GoFiles": ["b.go"]}))
        self.assertFalse(arch.excluded_all({"Error": {"Err": "no Go files in /x"}}))
        self.assertFalse(arch.excluded_all({"Error": {"Err": "x.go:1:1: expected 'package'"}}))
        self.assertFalse(arch.excluded_all({"GoFiles": ["a.go"]}))


class StubPackageNameTest(unittest.TestCase):
    def test_reads_a_non_test_file_first_and_strips_test_suffix(self):
        with tempfile.TemporaryDirectory() as d:
            directory = Path(d)
            (directory / "a_test.go").write_text("//go:build prod\n\npackage other_test\n")
            (directory / "b.go").write_text("// Doc.\n//go:build prod\n\npackage winsvc\n")
            pkg = {"IgnoredGoFiles": ["a_test.go", "b.go"]}
            self.assertEqual(arch.stub_package_name(directory, pkg), "winsvc")
            (directory / "b.go").unlink()
            pkg = {"IgnoredGoFiles": ["a_test.go"]}
            self.assertEqual(arch.stub_package_name(directory, pkg), "other")

    def test_falls_back_to_the_directory_name(self):
        with tempfile.TemporaryDirectory() as d:
            directory = Path(d) / "svc"
            directory.mkdir()
            self.assertEqual(arch.stub_package_name(directory, {}), "svc")


class GoEnvTest(unittest.TestCase):
    def test_host_changes_nothing(self):
        self.assertEqual(arch.go_env(None), {})

    def test_tags_go_in_goflags_after_existing_flags(self):
        config = Config("windows", "amd64", False, ("prod", "x"))
        with mock.patch.dict(os.environ, {"GOFLAGS": "-mod=mod"}):
            env = arch.go_env(config)
        self.assertEqual(env["GOFLAGS"], "-mod=mod -tags=prod,x")
        self.assertEqual((env["GOOS"], env["GOARCH"], env["CGO_ENABLED"]), ("windows", "amd64", "0"))
        with mock.patch.dict(os.environ, {}, clear=True):
            self.assertNotIn("GOFLAGS", arch.go_env(Config("linux", "amd64", True)))


class GoDirsTest(unittest.TestCase):
    def test_skips_git_and_node_modules(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            for rel in ("a/x.go", "a/b/y_test.go", ".git/z.go", "web/node_modules/m/z.go", "c/readme.md"):
                (root / rel).parent.mkdir(parents=True, exist_ok=True)
                (root / rel).write_text("package x\n")
            self.assertEqual(arch.go_dirs(root), [root / "a", root / "a" / "b"])


class GoUnderSkippedTest(unittest.TestCase):
    def test_finds_go_files_deep_in_node_modules_only(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            for rel in ("a/x.go", ".git/z.go", "web/node_modules/m/readme.md"):
                (root / rel).parent.mkdir(parents=True, exist_ok=True)
                (root / rel).write_text("package x\n")
            self.assertFalse(arch.go_under_skipped(root))
            (root / "web/node_modules/flatted/golang/pkg/flatted").mkdir(parents=True)
            (root / "web/node_modules/flatted/golang/pkg/flatted/flatted.go").write_text("package flatted\n")
            self.assertTrue(arch.go_under_skipped(root))

    def test_host_run_uses_a_copy_without_node_modules(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            (root / "a").mkdir()
            (root / "a/x.go").write_text("package a\n")
            (root / "web/node_modules/m").mkdir(parents=True)
            (root / "web/node_modules/m/m.go").write_text("package m\n")
            seen = []

            def fake_lint(project, config):
                seen.append(sorted(p.relative_to(project).as_posix() for p in project.rglob("*.go")))
                return mock.Mock(returncode=0, stdout="", stderr="")

            with mock.patch.object(arch, "stubs_for", return_value={}), \
                    mock.patch.object(arch, "arch_lint", side_effect=fake_lint):
                result = arch.run_config(root, None)
            self.assertEqual(result.status, 0)
            self.assertEqual(seen, [["a/x.go"]])


if __name__ == "__main__":
    unittest.main()
