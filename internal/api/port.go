// Package api is the public interface (port) of the api module. It owns:
// Handlers generated from OpenAPI; thin mapping to services.
//
// This package will hold the HTTP handler that cmd/gumption mounts;
// handlers are generated from api/openapi.yaml (human-owned) and map to
// service ports. Implementations live in subpackages of internal/api/,
// which only this module and cmd/gumption may import (docs/adr/0002-module-
// ports-and-implementations.md). Read AGENTS.md in this directory before
// changing the module.
package api
