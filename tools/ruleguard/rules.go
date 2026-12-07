//go:build ruleguard

// Package gorules holds the project's custom lint rules. golangci-lint loads
// this file through gocritic's ruleguard checker (see .golangci.yml). The
// build tag keeps it out of normal builds and out of the binary, but
// golangci-lint type-checks it, so github.com/quasilyte/go-ruleguard/dsl must
// stay in go.mod and go.sum: without it `just lint` cannot start.
//
// Each rule has a canary in scripts/lint_canaries.py.
package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// nakedGoroutine forbids `go` statements. A goroutine started directly has no
// owner: nothing recovers its panic, waits for it on shutdown, or cancels it.
// internal/platform is the only place allowed to start goroutines (the
// exemption is a path exclusion in .golangci.yml); everything else uses the
// supervised helpers that module provides.
func nakedGoroutine(m dsl.Matcher) {
	m.Match(`go $f($*_)`).
		Report(`naked goroutine: start goroutines through internal/platform, not with a bare go statement`)
}

// longFuncLit applies the 80-line function limit to function literals. funlen
// only measures declarations, so without this rule `var f = func() { ... }`
// could be any length. The count matches funlen's: the lines after the line
// `func` is on, up to the closing brace (so a signature spread over several
// lines counts). Over 80 such lines means the literal's text has at least 82
// line breaks.
func longFuncLit(m dsl.Matcher) {
	m.Match(`func($*_) $*_ { $*_ }`).
		Where(m["$$"].Text.Matches(`^(?:[^\n]*\n){82}`)).
		Report(`function literal is too long (over 80 lines)`)
}
