#!/usr/bin/env python3
"""Fail if Go code switches off a lint rule that may never be switched off.

nolintlint already requires every //nolint to name its linter and give a
reason. That is not enough for the structural rules: `//nolint:funlen // big`
would let a 300-line function through with no human in the loop. So this
script rejects //nolint for the size limits (funlen, revive), for the custom
rules (gocritic: naked goroutines, long function literals), for everything
at once (`all`, or a bare //nolint), and for nolintlint itself, which would
hide a malformed directive. Directives are read the way golangci-lint reads
them: any run of slashes and spaces before `nolint`; the linter list is the
text after `nolint:` up to the next `//`, split on commas, in any letter
case; a list that starts with `all` means all. Two more ways around the
rules are rejected:

- revive's own `//revive:disable` and `//revive:enable` comments;
- `//line` and `/*line` directives, which move reported positions and make
  funlen miscount.

Generated files are skipped, because golangci-lint does not lint them either
(.golangci.yml, `generated: strict`): the standard "// Code generated ... DO
NOT EDIT." line comment must come before the package clause. When in doubt
the file is checked.

Usage: check_nolint.py FILE...   (run by `just lint` on every Go file)
"""

from __future__ import annotations

import re
import sys

FORBIDDEN = {"funlen", "revive", "gocritic", "all", "nolintlint"}
# //nolint or //nolint:<list>; the list runs to the next // or the line end.
# golangci-lint strips every leading slash and space, so `// / nolint` counts.
NOLINT = re.compile(r"//[/\s]*nolint\b(?::((?:(?!//).)*))?", re.IGNORECASE)
REVIVE = re.compile(r"//\s*revive:(?:disable|enable)\b", re.IGNORECASE)
# The compiler honours //line only at the start of a line and /*line anywhere.
LINE = re.compile(r"^//line |/\*line ")
GENERATED = re.compile(r"^// Code generated .* DO NOT EDIT\.$")


def is_generated(text: str) -> bool:
    """True if `text` has the generated-code header before its package clause.

    A block comment before the package clause could be hiding the header from
    the compiler's point of view, so such a file counts as hand-written.
    """
    header = False
    # Only "\n" ends a line in Go; str.splitlines() would also split on
    # characters such as U+2028 that Go treats as part of a comment.
    for line in text.split("\n"):
        if line.startswith("package "):
            return header
        if "/*" in line:
            return False
        header = header or bool(GENERATED.match(line))
    return False


def violations(text: str) -> list[tuple[int, str]]:
    """Return (line number, reason) for each forbidden directive in `text`."""
    if is_generated(text):
        return []
    found = []
    for number, line in enumerate(text.split("\n"), start=1):
        for match in NOLINT.finditer(line):
            names = {n.strip().lower() for n in (match.group(1) or "").split(",") if n.strip()}
            if not names:
                found.append((number, "bare //nolint suppresses every linter"))
            # golangci-lint takes any list that begins with "all" as "all".
            names = {"all" if name.startswith("all") else name for name in names}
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
