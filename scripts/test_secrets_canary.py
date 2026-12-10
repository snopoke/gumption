"""Tests for scripts/secrets_canary.py (run by `just harness`; needs gitleaks from mise.toml)."""
from __future__ import annotations

import io
import shutil
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path

import secrets_canary


@unittest.skipUnless(shutil.which("gitleaks"), "gitleaks is not on PATH (mise install)")
class SecretsCanary(unittest.TestCase):
    def run_canary(self, files: dict[str, str]) -> int:
        with tempfile.TemporaryDirectory() as tmp:
            for name, text in files.items():
                (Path(tmp) / name).write_text(text)
            with redirect_stdout(io.StringIO()), redirect_stderr(io.StringIO()):
                return secrets_canary.main(Path(tmp))

    def test_passes_with_the_project_config(self):
        with redirect_stdout(io.StringIO()):
            self.assertEqual(secrets_canary.main(), 0)

    def test_allowlist_everything_config_fails(self):
        config = '[extend]\nuseDefault = true\n\n[allowlist]\npaths = [".*"]\n'
        self.assertEqual(self.run_canary({".gitleaks.toml": config}), 1)

    def test_config_without_rules_fails(self):
        self.assertEqual(self.run_canary({".gitleaks.toml": 'title = "empty"\n'}), 1)


if __name__ == "__main__":
    unittest.main()
