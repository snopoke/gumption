// Package ingest is the public interface (port) of the ingest module. It
// owns: HTTP intake, ingest-key auth, decoding, validation, batching, write
// to EventSink.
//
// This package holds Service, the batch intake that the api mounts on
// POST /ingest/v1/events (docs/design.md -> Wire protocol), its request and
// result types and errors, and will hold the EventSink that other modules
// (probes) write samples to. Implementations live in subpackages of
// internal/ingest/, which only this module and cmd/gumption may import
// (docs/adr/0002-module-ports-and-implementations.md). Read AGENTS.md in
// this directory before changing the module.
package ingest

import (
	"context"
	"errors"
	"io"
)

// Batch limits of protocol v1 (docs/design.md -> Wire protocol). A batch
// larger than either is refused whole with ErrTooLarge.
const (
	// MaxBatchEvents is the most events (non-empty lines) one batch holds.
	MaxBatchEvents = 1000
	// MaxBatchBytes is the most bytes of a batch: of the body as sent, and
	// of the NDJSON after decompression.
	MaxBatchBytes = 1 << 20
)

// Content encodings of a batch body.
const (
	EncodingGzip     = "gzip"
	EncodingIdentity = "identity"
)

// Errors that refuse a whole batch. Service wraps them with a detail that is
// safe to show the client, except ErrUnauthorized and ErrUnavailable, whose
// wrapped causes may hold internals and must not be shown.
var (
	// ErrUnauthorized: the ingest key is missing, unknown, revoked or expired.
	ErrUnauthorized = errors.New("ingest: unauthorized")
	// ErrUnsupportedEncoding: the content encoding is neither gzip nor identity.
	ErrUnsupportedEncoding = errors.New("ingest: unsupported content encoding")
	// ErrMalformed: the body cannot be read, for example it is not gzip.
	ErrMalformed = errors.New("ingest: malformed batch")
	// ErrTooLarge: the batch breaks MaxBatchEvents or MaxBatchBytes.
	ErrTooLarge = errors.New("ingest: batch too large")
	// ErrUnavailable: the key could not be checked or the events could not
	// be stored. The client should resend the batch later.
	ErrUnavailable = errors.New("ingest: unavailable")
)

// Batch is one POST /ingest/v1/events request.
type Batch struct {
	// Key is the ingest key secret from `Authorization: Bearer <key>`;
	// empty when the request has none.
	Key string
	// Encoding is the Content-Encoding: EncodingGzip, EncodingIdentity, or
	// empty (identity).
	Encoding string
	// Body is NDJSON, one event per line, compressed as Encoding says.
	Body io.Reader
}

// LineError says why one line of a batch was rejected.
type LineError struct {
	Line   int    // 1-based line number in the decompressed body
	Field  string // the field path that broke a rule; empty when the whole line is malformed
	Reason string
}

// Result is the outcome of a batch that was read.
type Result struct {
	Accepted int         // events stored
	Rejected []LineError // one per rejected line, in line order
}

// Service takes batches of events.
type Service interface {
	// IngestBatch authenticates the batch's key, decodes the body, checks
	// every line on its own, and stores the events that pass with the
	// server's receive time. One bad line never fails the batch: it is
	// listed in Result.Rejected. The error is non-nil, wrapping one of
	// the Err* values above, only when the whole batch is refused; then no
	// event of it counts as stored, and the client may resend it.
	IngestBatch(ctx context.Context, b Batch) (Result, error)
}
