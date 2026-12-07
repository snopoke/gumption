// Package notify is the public interface (port) of the notify module. It
// owns: Notifier port + built-in plugins (Slack, Instatus, webhook, email).
//
// This package will hold the Notifier interface; built-in notifiers live in
// subpackages. Implementations live in subpackages of internal/notify/,
// which only this module and cmd/gumption may import (docs/adr/0002-module-
// ports-and-implementations.md). Read AGENTS.md in this directory before
// changing the module.
package notify
