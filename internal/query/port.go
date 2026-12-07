// Package query is the public interface (port) of the query module. It
// owns: Turns MetricQuery and RunListQuery into store reads; picks raw,
// 1-minute or 1-hour tier.
//
// This package will hold the query service that runs a MetricQuery or
// RunListQuery against the EventStore port. Implementations live in
// subpackages of internal/query/, which only this module and cmd/gumption
// may import (docs/adr/0002-module-ports-and-implementations.md). Read
// AGENTS.md in this directory before changing the module.
package query
