// Package api is the public interface (port) of the api module. It owns:
// Handlers generated from OpenAPI; thin mapping to services.
//
// The HTTP handler that cmd/gumption mounts is built by internal/api/server
// from the stubs that `just gen` generates into internal/api/gen from
// api/openapi.yaml (human-owned). Implementations live in subpackages of
// internal/api/, which only this module and cmd/gumption may import
// (docs/adr/0002-module-ports-and-implementations.md). Read AGENTS.md in this
// directory before changing the module.
package api

import "context"

// ReadinessCheck reports whether one dependency the server needs (a database,
// a store) is usable. GET /readyz runs every registered check and answers 503
// if any fails. Other modules provide checks; cmd/gumption registers them.
type ReadinessCheck interface {
	// Name identifies the dependency in the /readyz response, for example
	// "postgres". It must be stable and unique among the registered checks.
	Name() string
	// Check returns nil when the dependency is usable. It must honour ctx's
	// deadline. The error text is shown in the /readyz response, so it must
	// not contain secrets.
	Check(ctx context.Context) error
}
