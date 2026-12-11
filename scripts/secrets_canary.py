#!/usr/bin/env python3
"""Prove `gitleaks git` still fails on a committed secret.

The same idea as the lint canaries: a scanner that silently stops finding
anything (a broken install, a config that allowlists everything, a changed
exit code) would leave the secrets check green forever. This script builds a
throwaway git repository outside the project, commits a file holding a
freshly generated, syntactically valid GitHub token, and requires gitleaks
to exit 1 on it. A control repository with the same file minus the token must
exit 0, so the canary fails for the right reason.

The canary repository gets the project's gitleaks files (CONFIG_FILES, the
ones gitleaks reads from the directory it scans) and the same environment
(GITLEAKS_CONFIG included), so it is scanned with the project's effective
configuration: a `.gitleaks.toml` that allowlists everything turns the canary
red. Both files are human-owned (.github/CODEOWNERS).

The token is random and generated at run time, so no secret-looking string is
ever committed here. Run by `just secrets` (part of `just check` and `just security`).
"""
from __future__ import annotations

import secrets
import string
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

# Files gitleaks reads from the scanned directory: its config and its
# fingerprint ignore list.
CONFIG_FILES = (".gitleaks.toml", ".gitleaksignore")

GITLEAKS = ("gitleaks", "git", "--no-banner", "--redact", "--exit-code", "1")


def fake_github_token() -> str:
    alphabet = string.ascii_letters + string.digits
    return "ghp_" + "".join(secrets.choice(alphabet) for _ in range(36))


def scan(contents: str, project: Path) -> int:
    with tempfile.TemporaryDirectory(prefix="gumption-secrets-canary-") as tmp:
        repo = Path(tmp)
        git = ["git", "-C", tmp, "-c", "user.name=canary", "-c", "user.email=canary@example.invalid"]
        subprocess.run([*git, "init", "-q"], check=True)
        for name in CONFIG_FILES:
            if (project / name).is_file():
                (repo / name).write_bytes((project / name).read_bytes())
        (repo / "config.py").write_text(contents)
        subprocess.run([*git, "add", "-A"], check=True)
        subprocess.run([*git, "commit", "-q", "-m", "canary"], check=True)
        result = subprocess.run([*GITLEAKS, tmp], capture_output=True, text=True, check=False)
        return result.returncode


def main(project: Path = ROOT) -> int:
    leak = scan(f'GITHUB_TOKEN = "{fake_github_token()}"\n', project)
    control = scan('GITHUB_TOKEN = "read from the environment"\n', project)
    if leak != 1:
        print(f"secrets canary: gitleaks exited {leak} on a committed GitHub token, want 1", file=sys.stderr)
        return 1
    if control != 0:
        print(f"secrets canary: gitleaks exited {control} on the control repository, want 0", file=sys.stderr)
        return 1
    print("secrets canary: ok (a committed token fails, the control passes)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
