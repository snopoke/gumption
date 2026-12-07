// Package ingest is the public interface (port) of the ingest module. It
// owns: HTTP intake, ingest-key auth, decoding, validation, batching, write
// to EventSink.
//
// This package will hold the EventSink that other modules (probes) write
// samples to, and the ingest service the api mounts. Implementations live
// in subpackages of internal/ingest/, which only this module and
// cmd/gumption may import (docs/adr/0002-module-ports-and-
// implementations.md). Read AGENTS.md in this directory before changing the
// module.
package ingest
