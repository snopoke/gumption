"""Unit tests for the lint guards: check_nolint.py and lint_canaries.check()."""

import unittest

import check_nolint
import lint_canaries
from lint_canaries import Case


class CheckNolintTest(unittest.TestCase):
    def reasons(self, line):
        return [reason for _, reason in check_nolint.violations(line)]

    def test_forbidden_suppressions_are_reported(self):
        for line in (
            "func f() { //nolint:funlen // long on purpose",
            "//nolint:revive // big file",
            "go work() //nolint:gocritic // fire and forget",
            "x() //nolint:errcheck,funlen // two at once",
            "x() //nolint:errcheck, funlen // spaced list",
            "x() // nolint:funlen // spaced directive",
            "x() //nolint:all // everything",
            "x() //nolint",
            "x() //nolint // reason",
        ):
            with self.subTest(line=line):
                self.assertTrue(self.reasons(line))

    def test_allowed_lines_pass(self):
        for line in (
            "x() //nolint:errcheck // best effort cleanup",
            "x() //nolint:gosec,errcheck // fixture",
            "// the nolinter is not a directive",
            'const s = "funlen revive gocritic"',
        ):
            with self.subTest(line=line):
                self.assertEqual(self.reasons(line), [])

    def test_line_numbers(self):
        got = check_nolint.violations("package a\n\nx() //nolint:funlen // why\n")
        self.assertEqual(got, [(3, "//nolint:funlen is not allowed")])


class CanaryCheckTest(unittest.TestCase):
    CASES = [
        Case("canary", "a/a.go", "", frozenset({"funlen"})),
        Case("control", "b/b.go", "", frozenset()),
    ]

    def test_expected_report_passes(self):
        self.assertEqual(lint_canaries.check(self.CASES, {"a/a.go": {"funlen"}}), [])

    def test_silent_canary_fails(self):
        self.assertEqual(len(lint_canaries.check(self.CASES, {})), 1)

    def test_extra_linter_on_canary_fails(self):
        found = {"a/a.go": {"funlen", "unused"}}
        self.assertEqual(len(lint_canaries.check(self.CASES, found)), 1)

    def test_reported_control_fails(self):
        found = {"a/a.go": {"funlen"}, "b/b.go": {"gocritic"}}
        self.assertEqual(len(lint_canaries.check(self.CASES, found)), 1)

    def test_issue_in_unknown_file_fails(self):
        found = {"a/a.go": {"funlen"}, "c/c.go": {"typecheck"}}
        self.assertEqual(len(lint_canaries.check(self.CASES, found)), 1)


if __name__ == "__main__":
    unittest.main()
