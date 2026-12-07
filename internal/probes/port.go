// Package probes is the public interface (port) of the probes module. It
// owns: BrokerProbe port + plugins; scheduled depth sampling.
//
// This package will hold the BrokerProbe interface; the scheduler writes
// samples to the ingest EventSink. Implementations live in subpackages of
// internal/probes/, which only this module and cmd/gumption may import
// (docs/adr/0002-module-ports-and-implementations.md). Read AGENTS.md in
// this directory before changing the module.
package probes
