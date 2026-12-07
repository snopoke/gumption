// Package eventstore is the public interface (port) of the eventstore
// module. It owns: EventStore port + ClickHouse adapter: inserts, run
// stitching, rollups, retention.
//
// This package will hold the EventStore interface; the ClickHouse adapter
// lives in a subpackage. Implementations live in subpackages of
// internal/eventstore/, which only this module and cmd/gumption may import
// (docs/adr/0002-module-ports-and-implementations.md). Read AGENTS.md in
// this directory before changing the module.
package eventstore
