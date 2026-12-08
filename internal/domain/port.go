// Package domain is the public interface (port) of the domain module. It
// owns: Event, run, and query types; merge rules; validation. Pure code, no
// I/O.
//
// This package holds the event types of protocol v1 and their validation
// (Event, ParseEvent, Validate; schema/event.v1.json is the wire contract),
// the run types and the merge rules that fold events into runs (Run, Merge,
// MergeEvents; docs/concepts/runs-and-merge-rules.md), and will hold the
// query types shared by every module.
// Implementations live in subpackages of internal/domain/, which only this
// module and cmd/gumption may import (docs/adr/0002-module-ports-and-
// implementations.md). Read AGENTS.md in this directory before changing the
// module.
package domain
