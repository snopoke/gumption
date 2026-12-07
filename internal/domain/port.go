// Package domain is the public interface (port) of the domain module. It
// owns: Event, run, and query types; merge rules; validation. Pure code, no
// I/O.
//
// This package will hold the event, run and query types shared by every
// module, the merge rules that fold events into runs, and validation.
// Implementations live in subpackages of internal/domain/, which only this
// module and cmd/gumption may import (docs/adr/0002-module-ports-and-
// implementations.md). Read AGENTS.md in this directory before changing the
// module.
package domain
