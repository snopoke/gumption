#!/usr/bin/env python3
"""Fail if Go code switches off a lint rule that may never be switched off.

nolintlint already requires every //nolint to name its linter and give a
reason. That is not enough for the structural rules: `//nolint:funlen // big`
would let a 300-line function through with no human in the loop. So the size
limits (funlen, revive) and the custom rules (gocritic: naked goroutines,
long function literals) cannot be suppressed, and neither can everything at
once (`all`, or a bare //nolint). Three more ways around them are rejected:

- linter names in any letter case (golangci-lint lower-cases them);
- revive's own `//revive:disable` and `//revive:enable` comments;
- `//line` and `/*line` directives, which move reported positions and make
  funlen miscount.

Files with the standard "Code generated ... DO NOT EDIT." header are skipped,
because golangci-lint does not lint them either (.golangci.yml).

Usage: check_nolint.py FILE...   (run by `just lint` on every Go file)
"""

from __future__ import annotations

import re
import sys

FORBIDDEN = {"funlen", "revive", "gocritic", "all"}
# //nolint, //nolint:a,b and the spaced forms golangci-lint also accepts.
NOLINT = re.compile(r"//\s*nolint\b(?::\s*([\w,\s-]*?))?(?=\s*(?://|$))", re.IGNORECASE)
REVIVE = re.compile(r"//\s*revive:(?:disable|enable)\b", re.IGNORECASE)
# The compiler honours //line only at the start of a line and /*line anywhere.
LINE = re.compile(r"^//line |/\*line ")
GENERATED = re.compile(r"^// Code generated .* DO NOT EDIT\.$", re.MULTILINE)


def violations(text: str) -> list[tuple[int, str]]:
    """Return (line number, reason) for each forbidden directive in `text`."""
    if GENERATED.search(text):
        return []
    found = []
    for number, line in enumerate(text.splitlines(), start=1):
        for match in NOLINT.finditer(line):
            names = {n.strip().lower() for n in (match.group(1) or "").split(",") if n.strip()}
            if not names:
                found.append((number, "bare //nolint suppresses every linter"))
            for name in sorted(names & FORBIDDEN):
                found.append((number, f"//nolint:{name} is not allowed"))
        if REVIVE.search(line):
            found.append((number, "//revive: directives are not allowed"))
        if LINE.search(line):
            found.append((number, "line directives are not allowed in hand-written code"))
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
