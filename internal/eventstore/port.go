// Package eventstore is the public interface (port) of the eventstore
// module. It owns: EventStore port + ClickHouse adapter: inserts, run
// stitching, rollups, retention.
//
// This package holds EventWriter, which ingest writes accepted events to
// (ReceivedEvent), and will hold the read side; the ClickHouse adapter
// lives in a subpackage. Implementations live in subpackages of
// internal/eventstore/, which only this module and cmd/gumption may import
// (docs/adr/0002-module-ports-and-implementations.md). Read AGENTS.md in
// this directory before changing the module.
package eventstore

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/snopoke/gumption/internal/domain"
)

// ReceivedEvent is an event that ingest accepted: the event as the client
// sent it, the project its ingest key belongs to, and the server's receive
// time. ReceivedAt is the server's clock, so it can be compared with
// Event.TS (the sender's clock) to measure clock skew (docs/design.md ->
// Clock skew).
type ReceivedEvent struct {
	ProjectID  uuid.UUID
	ReceivedAt time.Time // UTC; the same for every event of one batch
	Event      domain.Event
}

// EventWriter stores accepted events. Ingest calls it once per batch with
// every event of the batch that passed validation.
type EventWriter interface {
	// WriteEvents stores events. On error the caller treats the whole
	// batch as not stored and the client resends it; a writer may have
	// stored part of it, so the store collapses a resent event (same
	// project and event ID). The error text must not contain secrets.
	WriteEvents(ctx context.Context, events []ReceivedEvent) error
}
