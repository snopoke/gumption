// Package api is the public interface (port) of the api module. It owns:
// Handlers generated from OpenAPI; thin mapping to services.
//
// The HTTP contract is api/openapi.yaml (human-owned). `just gen` generates
// the server interfaces into internal/api/gen; internal/api/httpapi
// implements them and builds the http.Handler that cmd/gumption mounts.
// Implementations live in subpackages of internal/api/, which only this
// module and cmd/gumption may import (docs/adr/0002-module-ports-and-
// implementations.md). Read AGENTS.md in this directory before changing the
// module.
package api

import "context"

// ReadinessCheck reports whether one dependency of the process can serve
// requests. GET /readyz runs every registered check and answers 503 naming
// the ones that fail. Modules that own a dependency (eventstore, metastore)
// provide their check; cmd/gumption passes them to the handler.
type ReadinessCheck interface {
	// Name identifies the dependency in a failed readiness response, for
	// example "clickhouse". It must be stable and must not contain secrets.
	Name() string
	// Ready returns nil when the dependency answers. It must return promptly
	// once ctx is done.
	Ready(ctx context.Context) error
}
