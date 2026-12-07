// Package alerting is the public interface (port) of the alerting module.
// It owns: Rule evaluation, alert state machine, dispatch with cooldown.
//
// This package will hold the alert evaluator the worker role runs and the
// rule service the api uses. Implementations live in subpackages of
// internal/alerting/, which only this module and cmd/gumption may import
// (docs/adr/0002-module-ports-and-implementations.md). Read AGENTS.md in
// this directory before changing the module.
package alerting
