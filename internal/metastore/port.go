// Package metastore is the public interface (port) of the metastore module.
// It owns: PostgreSQL via sqlc: projects, users, rules, dashboards, error-
// group status.
//
// This package will hold the store interfaces for projects, users, rules,
// dashboards and error-group status; the sqlc-backed PostgreSQL adapter
// lives in a subpackage. Implementations live in subpackages of
// internal/metastore/, which only this module and cmd/gumption may import
// (docs/adr/0002-module-ports-and-implementations.md). Read AGENTS.md in
// this directory before changing the module.
package metastore
