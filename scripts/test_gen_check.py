"""Tests for gen_check.py, with a stand-in generator so they run in a second.

Run: python3 -m unittest discover -s scripts -p 'test_*.py'
"""
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import gen_check  # noqa: E402

# Stand-in for `just gen`: writes gen/out.txt from spec.txt, like a real
# generator, after clearing the directory.
FAKE_GEN = (
    sys.executable, "-c",
    "import pathlib, shutil; shutil.rmtree('gen', ignore_errors=True); "
    "pathlib.Path('gen').mkdir(); "
    "pathlib.Path('gen/out.txt').write_text('from ' + pathlib.Path('spec.txt').read_text())",
)


class GenCheckTest(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = Path(self._tmp.name)
        subprocess.run(["git", "init", "-q"], cwd=self.root, check=True)
        (self.root / ".gitignore").write_text("ignored/\n")
        self.write("spec.txt", "v1")
        self.write("gen/out.txt", "from v1")

    def tearDown(self):
        self._tmp.cleanup()

    def write(self, rel, text):
        p = self.root / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(text)

    def check(self):
        return gen_check.check(self.root, FAKE_GEN, ("gen",))

    def test_up_to_date_passes(self):
        self.assertEqual(self.check(), [])

    def test_hand_edited_file_is_stale(self):
        self.write("gen/out.txt", "from v1 // edited")
        [p] = self.check()
        self.assertTrue(p.startswith("stale: gen/out.txt"), p)

    def test_uncommitted_contract_change_without_regenerating_is_stale(self):
        self.write("spec.txt", "v2")
        [p] = self.check()
        self.assertTrue(p.startswith("stale: gen/out.txt"), p)

    def test_missing_file(self):
        (self.root / "gen/out.txt").unlink()
        [p] = self.check()
        self.assertTrue(p.startswith("missing: gen/out.txt"), p)

    def test_extra_file(self):
        self.write("gen/old.txt", "left over")
        [p] = self.check()
        self.assertTrue(p.startswith("extra: gen/old.txt"), p)

    def test_extra_file_in_subdirectory(self):
        self.write("gen/sub/x.txt", "x")
        [p] = self.check()
        self.assertTrue(p.startswith("extra: gen/sub/x.txt"), p)

    def test_generator_failure_fails(self):
        (self.root / "spec.txt").unlink()
        [p] = self.check()
        self.assertIn("failed", p)

    def test_project_is_not_modified(self):
        self.write("spec.txt", "v2")
        self.check()
        self.assertEqual((self.root / "gen/out.txt").read_text(), "from v1")

    def test_ignored_files_are_not_copied(self):
        self.write("ignored/big.bin", "x")
        self.assertNotIn("ignored/big.bin", gen_check.project_files(self.root))
        self.assertIn("spec.txt", gen_check.project_files(self.root))

    def test_linked_dependencies_reach_the_generator(self):
        # The generator needs a file from an ignored directory (as
        # openapi-typescript needs web/node_modules): linked, not copied.
        self.write("ignored/tool.txt", "tool")
        gen = (sys.executable, "-c",
               "import pathlib; assert pathlib.Path('ignored/tool.txt').read_text() == 'tool'")
        self.assertIn("failed", gen_check.check(self.root, gen, (), ())[0])
        self.assertEqual(gen_check.check(self.root, gen, (), ("ignored", "absent")), [])
        self.assertEqual((self.root / "ignored/tool.txt").read_text(), "tool")

    def test_real_generated_dirs_exist(self):
        for d in gen_check.GENERATED_DIRS:
            self.assertTrue((gen_check.ROOT / d).is_dir(), d)


if __name__ == "__main__":
    unittest.main()
