//go:build ruleguard

// Package gorules holds the project's custom lint rules. golangci-lint loads
// this file through gocritic's ruleguard checker (see .golangci.yml); the
// build tag keeps it out of normal builds, so the DSL import needs no entry
// in go.mod.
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
