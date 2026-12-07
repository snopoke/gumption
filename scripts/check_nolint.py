#!/usr/bin/env python3
"""Fail if Go code switches off a lint rule in a way the project does not allow.

nolintlint already requires every //nolint to name its linter and give a
reason. That is not enough for the structural rules: `//nolint:funlen // big`
would let a 300-line function through with no human in the loop. So //nolint
is not allowed for the size limits (funlen, revive), for the custom rules
(gocritic: naked goroutines, long function literals), for everything at once
(`all`), or for nolintlint itself, which would hide a malformed directive.

golangci-lint reads directives loosely (extra slashes and spaces, any letter
case, Unicode case folding, a junk tail after the list), and every loose form
is a way past a check that tries to read them the same way. So this script
does not try. It accepts exactly one spelling and rejects everything else
that looks like a directive:

    //nolint:name[,name...] // reason

with lower-case ASCII names and no spaces before the reason's `//`.

Some linters also honour suppression comments of their own, which name no
linter for nolintlint to check and need no reason. All of them are rejected,
so //nolint stays the only way to silence a finding:

    #nosec, //gosec:      gosec (.golangci.yml also sets gosec `nosec: true`)
    //exhaustive:         exhaustive (ignore, enforce, defrequire)
    //lint:               nilerr (staticcheck's ignore and file-ignore too,
                          though golangci-lint does not apply them today)
    //revive:             revive (disable, enable)
    @contextcheck(        contextcheck (req_has_ctx)
    //nozero              makezero (any comment that starts with "nozero")
    //bodyclose:          bodyclose (handled, on a function's doc comment)

contextcheck also skips a whole function whose doc comment starts with
"//nolint:" and contains the word "contextcheck" anywhere, the reason
included. So a //nolint whose reason mentions contextcheck must also list it.
And unparam skips a whole file whose first comment contains "Code generated"
or "DO NOT EDIT" anywhere, and revive skips a file with a line of the form
"// Code generated ... DO NOT EDIT." anywhere, so a hand-written file may not
contain either phrase at all.

They are matched as loosely as nolint (any letter case, extra slashes and
spaces, block comments). makezero reads a block comment's text with the `/*`
and leading blank lines removed, so `nozero` is also rejected when it opens a
block comment on a later line than the `/*`. `//line` and `/*line`
directives are rejected too: they move reported positions and make funlen
miscount.

Generated files are skipped, because golangci-lint does not lint them either
(.golangci.yml, `generated: strict`): the standard "// Code generated ... DO
NOT EDIT." line comment must come before the package clause. When in doubt
(a block comment, byte-order mark or carriage return before the package
clause) the file is checked. Files are read with newline="", so a lone
carriage return is not taken for a line break: Go does not end a line there.

Usage: check_nolint.py FILE...   (run by `just lint` on every Go file)
"""

from __future__ import annotations

import re
import sys

FORBIDDEN = {"funlen", "revive", "gocritic", "all", "nolintlint"}
# Anything golangci-lint could take for a directive: it strips every leading
# slash and space before looking for "nolint".
NOLINT = re.compile(r"//[/\s]*nolint", re.IGNORECASE)
# The one accepted spelling, anchored where NOLINT matched.
CANONICAL = re.compile(r"//nolint:([a-z0-9]+(?:,[a-z0-9]+)*) // \S")
# A linter's own directive, written as loosely as golangci-lint reads nolint.
OWN_DIRECTIVES = [(re.compile(r"#\s*nosec", re.IGNORECASE), "#nosec comments are not allowed")] + [
    (re.compile(rf"(?://|/\*)[/\s]*{tool}\s*:", re.IGNORECASE), f"//{tool}: directives are not allowed")
    for tool in ("gosec", "exhaustive", "lint", "revive", "bodyclose")
] + [
    (re.compile(r"@\s*contextcheck", re.IGNORECASE), "@contextcheck annotations are not allowed"),
    # re.ASCII: Go's \b counts only ASCII as word characters, so `nozeroé`
    # still matches makezero's `^\s*nozero\b`.
    (re.compile(r"(?://|/\*)[/\s]*nozero\b", re.IGNORECASE | re.ASCII), "nozero comments are not allowed"),
    (
        re.compile(r"Code generated|DO NOT EDIT"),
        "hand-written files must not say 'Code generated' or 'DO NOT EDIT' (unparam and revive skip them)",
    ),
]
# makezero matches `^\s*nozero\b` against a block comment's text, which can
# start on a later line than its `/*`.
BLOCK_NOZERO = re.compile(r"/\*\s*nozero\b", re.IGNORECASE | re.ASCII)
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
        if re.match(r"package\s", line):
            return header
        if "/*" in line or "\r" in line or "\ufeff" in line:
            return False
        header = header or bool(GENERATED.match(line))
    return False


def violations(text: str) -> list[tuple[int, str]]:
    """Return (line number, reason) for each forbidden directive in `text`."""
    if is_generated(text):
        return []
    found = []
    for number, line in enumerate(text.split("\n"), start=1):
        # Go drops carriage returns from line comments before tools see them.
        line = line.replace("\r", "")
        for match in NOLINT.finditer(line):
            canonical = CANONICAL.match(line, match.start())
            if not canonical:
                found.append((number, "write //nolint:name[,name] // reason exactly"))
                continue
            # golangci-lint takes any list that begins with "all" as "all".
            names = {"all" if n.startswith("all") else n for n in canonical.group(1).split(",")}
            for name in sorted(names & FORBIDDEN):
                found.append((number, f"//nolint:{name} is not allowed"))
            if "contextcheck" in line and "contextcheck" not in names:
                found.append((number, "a //nolint that mentions contextcheck must list it"))
        for pattern, reason in OWN_DIRECTIVES:
            if pattern.search(line):
                found.append((number, reason))
        if LINE.search(line):
            found.append((number, "line directives are not allowed in hand-written code"))
    # Go drops carriage returns from block comments too; line numbers are kept.
    bare = text.replace("\r", "")
    for match in BLOCK_NOZERO.finditer(bare):
        number = bare.count("\n", 0, match.start()) + 1
        if (number, "nozero comments are not allowed") not in found:
            found.append((number, "nozero comments are not allowed"))
    return found


def main(paths: list[str]) -> int:
    failed = False
    for path in paths:
        with open(path, encoding="utf-8", newline="") as handle:
            for number, reason in violations(handle.read()):
                print(f"{path}:{number}: {reason} (fix the code instead)", file=sys.stderr)
                failed = True
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
