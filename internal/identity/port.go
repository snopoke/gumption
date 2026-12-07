// Package identity is the public interface (port) of the identity module.
// It owns: Users, sessions, invites, API tokens, project membership,
// authorisation checks.
//
// This package will hold authentication and the authorisation checks the
// api calls for every operation. Implementations live in subpackages of
// internal/identity/, which only this module and cmd/gumption may import
// (docs/adr/0002-module-ports-and-implementations.md). Read AGENTS.md in
// this directory before changing the module.
package identity
