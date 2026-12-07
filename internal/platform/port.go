// Package platform is the public interface (port) of the platform module.
// It owns: Config, logging, self-metrics, clock, ID generation.
//
// This package will hold configuration loading, the structured logger,
// self-metrics, the Clock and ID generators (UUIDv7), and the supervised
// goroutine helpers every other module uses instead of a bare go statement.
// Implementations live in subpackages of internal/platform/, which only
// this module and cmd/gumption may import (docs/adr/0002-module-ports-and-
// implementations.md). Read AGENTS.md in this directory before changing the
// module.
package platform
