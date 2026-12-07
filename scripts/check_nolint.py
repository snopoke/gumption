#!/usr/bin/env python3
"""Fail if Go code suppresses a lint rule that may never be suppressed.

nolintlint already requires every //nolint to name its linter and give a
reason. That is not enough for the structural rules: `//nolint:funlen // big`
would let a 300-line function through with no human in the loop. The size
limits (funlen, revive) and the custom rules (gocritic: naked goroutines,
long function literals) therefore cannot be suppressed at all; neither can
everything at once (`all`, or a bare //nolint).

Usage: check_nolint.py FILE...   (run by `just lint` on every Go file)
"""

from __future__ import annotations

import re
import sys

FORBIDDEN = {"funlen", "revive", "gocritic", "all"}
# //nolint, //nolint:a,b and the spaced forms golangci-lint also accepts.
DIRECTIVE = re.compile(r"//\s*nolint\b(?::\s*([\w,\s-]*?))?(?=\s*(?://|$))")


def violations(text: str) -> list[tuple[int, str]]:
    """Return (line number, reason) for each forbidden suppression in `text`."""
    found = []
    for number, line in enumerate(text.splitlines(), start=1):
        for match in DIRECTIVE.finditer(line):
            names = {n.strip() for n in (match.group(1) or "").split(",") if n.strip()}
            if not names:
                found.append((number, "bare //nolint suppresses every linter"))
            for name in sorted(names & FORBIDDEN):
                found.append((number, f"//nolint:{name} is not allowed"))
    return found


def main(paths: list[str]) -> int:
    failed = False
    for path in paths:
        with open(path, encoding="utf-8") as handle:
            for number, reason in violations(handle.read()):
                print(f"{path}:{number}: {reason} (fix the code instead)", file=sys.stderr)
                failed = True
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
