"""Tests for arch_canaries.py: the design table parser and the comparison.

The end-to-end run (go-arch-lint on a generated module) is `just arch-canaries`.
Run: python3 -m unittest discover -s scripts -p 'test_*.py'
"""
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import arch_canaries as ac  # noqa: E402

REPO = Path(__file__).resolve().parent.parent
DESIGN = (REPO / "docs" / "design.md").read_text()


def payload(deps=(), unmatched=ac.UNMAPPED, **extra):
    p = {
        "ArchWarningsDeps": [{"FileRelativePath": f, "ResolvedImportName": i} for f, i in deps],
        "ArchWarningsNotMatched": [{"FileRelativePath": f} for f in unmatched],
        "ExecutionWarnings": [],
        "OmittedCount": 0,
    }
    p.update(extra)
    return p


class ParseDesignTest(unittest.TestCase):
    def test_reads_the_real_table(self):
        rules = ac.parse_design(DESIGN)
        self.assertEqual(
            rules.modules,
            ["platform", "domain", "ingest", "eventstore", "metastore", "query",
             "identity", "alerting", "notify", "probes", "api"],
        )
        self.assertEqual(rules.deps["platform"], ())
        self.assertEqual(rules.deps["domain"], ("platform",))
        self.assertEqual(rules.deps["ingest"], ("platform", "domain", "eventstore", "metastore"))
        self.assertEqual(rules.deps["alerting"], ("platform", "domain", "query", "metastore", "notify"))
        self.assertEqual(rules.deps["probes"], ("platform", "domain", "ingest"))
        self.assertEqual(rules.deps["api"], ("platform", "domain") + ac.API_SERVICE_PORTS)
        self.assertEqual(rules.vendor_free, frozenset({"platform", "domain"}))

    def test_unreadable_cell_fails(self):
        bad = DESIGN.replace("| `platform`, `domain`, `eventstore` port |", "| eventstore |")
        self.assertNotEqual(bad, DESIGN)
        with self.assertRaisesRegex(ValueError, "query: cannot read"):
            ac.parse_design(bad)

    def test_unknown_module_in_cell_fails(self):
        bad = DESIGN.replace("`domain`, `query`, `metastore` port", "`domain`, `qeury`, `metastore` port")
        self.assertNotEqual(bad, DESIGN)
        with self.assertRaisesRegex(ValueError, "alerting"):
            ac.parse_design(bad)

    def test_changed_api_cell_fails(self):
        bad = DESIGN.replace("service ports only, never adapters", "`domain`")
        with self.assertRaisesRegex(ValueError, "api cell changed"):
            ac.parse_design(bad)

    def test_unknown_module_in_api_cell_fails(self):
        bad = DESIGN.replace("`platform`, `domain`, service ports only", "`platform`, `domian`, service ports only")
        self.assertNotEqual(bad, DESIGN)
        with self.assertRaisesRegex(ValueError, "api: cannot read"):
            ac.parse_design(bad)

    def test_api_cell_may_not_name_a_service_port_twice(self):
        bad = DESIGN.replace("`platform`, `domain`, service ports only", "`platform`, `query`, service ports only")
        self.assertNotEqual(bad, DESIGN)
        with self.assertRaisesRegex(ValueError, "api: cannot read"):
            ac.parse_design(bad)

    def test_every_module_may_import_platform_and_domain(self):
        rules = ac.parse_design(DESIGN)
        for m in rules.modules:
            if m != "platform":
                self.assertIn("platform", rules.deps[m], m)
            if m not in ("platform", "domain"):
                self.assertIn("domain", rules.deps[m], m)

    def test_missing_section_fails(self):
        with self.assertRaisesRegex(ValueError, "no '### Modules and boundaries'"):
            ac.parse_design("# nothing here\n")


class CompareTest(unittest.TestCase):
    def setUp(self):
        self.rules = ac.parse_design(DESIGN)
        self.want = ac.expected_violations(self.rules)

    def test_exact_match_passes(self):
        self.assertEqual(ac.compare(self.rules, payload(self.want)), [])

    def test_domain_importing_ingest_is_expected(self):
        self.assertIn(("/internal/domain/domain.go", ac.port_pkg("ingest")), self.want)

    def test_adapters_only_from_own_module(self):
        self.assertIn(("/internal/api/api.go", ac.impl_pkg("ingest")), self.want)
        self.assertIn(("/internal/ingest/ingest.go", ac.impl_pkg("ingest")), self.want)
        self.assertNotIn(("/internal/ingest/impl/impl.go", ac.port_pkg("ingest")), self.want)

    def test_external_test_may_import_own_port_only(self):
        f = "/internal/domain/domain_ext_test.go"
        self.assertNotIn((f, ac.port_pkg("domain")), self.want)
        self.assertIn((f, ac.impl_pkg("domain")), self.want)
        self.assertIn((f, ac.port_pkg("ingest")), self.want)

    def test_nested_subpackages_are_checked(self):
        nested = f"{ac.MODULE_PATH}/internal/ingest/adapter/nested"
        self.assertIn(("/internal/api/api.go", nested), self.want)
        self.assertIn(("/internal/domain/adapter/nested/nested_ext_test.go", ac.port_pkg("ingest")), self.want)
        self.assertNotIn(("/internal/ingest/impl/impl.go", nested), self.want)

    def test_lint_rules_may_import_no_module_or_vendor(self):
        tools = {(f, i) for f, i in self.want if f == ac.TOOLS_FILE}
        self.assertEqual(len(tools), 3)
        self.assertIn((ac.TOOLS_FILE, ac.VENDOR_IMPORT), tools)

    def test_second_command_must_be_unmapped(self):
        self.assertIn("/cmd/other/main.go", ac.UNMAPPED)
        problems = ac.compare(self.rules, payload(self.want, unmatched=ac.UNMAPPED[:2]))
        self.assertTrue(any("not reported: /cmd/other/main.go" in p for p in problems), problems)

    def test_missing_violation_is_too_loose(self):
        got = set(self.want)
        got.discard(("/internal/domain/domain.go", ac.port_pkg("ingest")))
        problems = ac.compare(self.rules, payload(got))
        self.assertEqual(len(problems), 1)
        self.assertIn("too loose: /internal/domain/domain.go", problems[0])

    def test_extra_violation_is_too_strict(self):
        got = self.want | {("/internal/query/query.go", ac.port_pkg("eventstore"))}
        problems = ac.compare(self.rules, payload(got))
        self.assertEqual(len(problems), 1)
        self.assertIn("too strict: /internal/query/query.go", problems[0])

    def test_unmapped_file_must_be_reported(self):
        problems = ac.compare(self.rules, payload(self.want, unmatched=ac.UNMAPPED[:1]))
        self.assertTrue(any("not reported: /plugins/" in p for p in problems), problems)

    def test_omitted_and_execution_warnings_fail(self):
        self.assertTrue(ac.compare(self.rules, payload(self.want, OmittedCount=3)))
        self.assertTrue(ac.compare(self.rules, payload(self.want, ExecutionWarnings=["x"])))


class ConfigProblemsTest(unittest.TestCase):
    def test_real_config_is_clean(self):
        self.assertEqual(ac.config_problems((REPO / ".go-arch-lint.yml").read_text()), [])

    def test_exclude_keys_are_rejected(self):
        problems = ac.config_problems("version: 3\nexcludeFiles:\n  - x\nexclude: [a]\n")
        self.assertTrue(any("'excludeFiles' is not allowed" in p for p in problems), problems)
        self.assertTrue(any("'exclude' is not allowed" in p for p in problems), problems)

    def test_quoted_exclude_keys_are_rejected(self):
        for text in ('"exclude": [internal/domain/merge]\n', "'excludeFiles':\n  - x\n"):
            with self.subTest(text=text):
                self.assertTrue(ac.config_problems("version: 3\n" + text))

    def test_unknown_top_level_key_is_rejected(self):
        for text in ("commonComponents: [platform]\n", "{exclude: [a]}\n", "---\n"):
            with self.subTest(text=text):
                problems = ac.config_problems("version: 3\n" + text)
                self.assertTrue(any("is not allowed" in p for p in problems), problems)

    def test_allowed_top_level_keys_pass(self):
        text = "# c\nversion: 3\n'workdir': .\nallow:\n  deepScan: true\nvendors: {}\ncomponents: {}\ndeps: {}\n"
        self.assertEqual(ac.config_problems(text), [])


class ModuleDirsTest(unittest.TestCase):
    def test_repo_matches_design(self):
        self.assertEqual(ac.module_dirs_match(ac.parse_design(DESIGN), REPO), [])

    def test_extra_and_missing_dirs_fail(self):
        rules = ac.parse_design(DESIGN)
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            for m in rules.modules[1:]:
                (root / "internal" / m).mkdir(parents=True)
            (root / "internal" / "extra").mkdir()
            problems = ac.module_dirs_match(rules, root)
        self.assertEqual(problems, [
            "internal/platform: in docs/design.md but missing",
            "internal/extra: not a module in docs/design.md",
        ])


if __name__ == "__main__":
    unittest.main()
