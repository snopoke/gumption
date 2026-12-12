// Package intake implements ingest.Service: it authenticates a batch's
// ingest key, decompresses and splits the NDJSON body, checks every line on
// its own with domain.ParseEvent, and writes the accepted events, stamped
// with the server's receive time, to an eventstore.EventWriter. It is an
// implementation of the ingest module; only internal/ingest and
// cmd/gumption may import it (ADR 0002).
package intake

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/snopoke/gumption/internal/domain"
	"github.com/snopoke/gumption/internal/eventstore"
	"github.com/snopoke/gumption/internal/ingest"
	"github.com/snopoke/gumption/internal/metastore"
)

// KeyAuthenticator finds the active ingest key of a secret. The metastore's
// IngestKeyStore implements it.
type KeyAuthenticator interface {
	// AuthenticateIngestKey returns the active key of secret, or an error
	// wrapping metastore.ErrNotFound when there is none.
	AuthenticateIngestKey(ctx context.Context, secret string) (metastore.IngestKey, error)
}

// Service implements ingest.Service.
type Service struct {
	keys   KeyAuthenticator
	writer eventstore.EventWriter
	now    func() time.Time
}

var _ ingest.Service = (*Service)(nil)

// Option configures a Service.
type Option func(*Service)

// WithClock sets the clock that stamps receive times (default time.Now).
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// New returns a Service that authenticates with keys and writes to writer.
func New(keys KeyAuthenticator, writer eventstore.EventWriter, opts ...Option) *Service {
	s := &Service{keys: keys, writer: writer, now: time.Now}
	for _, o := range opts {
		o(s)
	}
	return s
}

// IngestBatch implements ingest.Service.
func (s *Service) IngestBatch(ctx context.Context, b ingest.Batch) (ingest.Result, error) {
	key, err := s.authenticate(ctx, b.Key)
	if err != nil {
		return ingest.Result{}, err
	}
	body, err := readBody(b.Encoding, b.Body)
	if err != nil {
		return ingest.Result{}, err
	}
	lines, err := splitLines(body)
	if err != nil {
		return ingest.Result{}, err
	}
	receivedAt := s.now().UTC()
	var res ingest.Result
	events := make([]eventstore.ReceivedEvent, 0, len(lines))
	for _, l := range lines {
		e, lerr := checkLine(l.data)
		if lerr != nil {
			lerr.Line = l.number
			res.Rejected = append(res.Rejected, *lerr)
			continue
		}
		events = append(events, eventstore.ReceivedEvent{ProjectID: key.ProjectID, ReceivedAt: receivedAt, Event: e})
	}
	if len(events) > 0 {
		if err := s.writer.WriteEvents(ctx, events); err != nil {
			return ingest.Result{}, fmt.Errorf("%w: store events: %w", ingest.ErrUnavailable, err)
		}
	}
	res.Accepted = len(events)
	return res, nil
}

// authenticate returns the active key of secret. A missing or unknown key
// is ErrUnauthorized; any other failure (the metastore is down) is
// ErrUnavailable, so the client retries instead of giving up on its key.
func (s *Service) authenticate(ctx context.Context, secret string) (metastore.IngestKey, error) {
	if secret == "" {
		return metastore.IngestKey{}, fmt.Errorf("%w: no ingest key", ingest.ErrUnauthorized)
	}
	key, err := s.keys.AuthenticateIngestKey(ctx, secret)
	switch {
	case errors.Is(err, metastore.ErrNotFound):
		return metastore.IngestKey{}, fmt.Errorf("%w: %w", ingest.ErrUnauthorized, err)
	case err != nil:
		return metastore.IngestKey{}, fmt.Errorf("%w: check ingest key: %w", ingest.ErrUnavailable, err)
	}
	return key, nil
}

// readBody reads the whole body and decompresses it, refusing more than
// ingest.MaxBatchBytes before and after decompression.
func readBody(encoding string, r io.Reader) ([]byte, error) {
	// Content codings are case-insensitive (RFC 9110, 8.4.1); x-gzip is
	// gzip (RFC 9110, 8.4.1.3).
	switch strings.ToLower(encoding) {
	case "", ingest.EncodingIdentity:
		encoding = ingest.EncodingIdentity
	case ingest.EncodingGzip, "x-gzip":
		encoding = ingest.EncodingGzip
	default:
		return nil, fmt.Errorf("%w: %q; send gzip or identity", ingest.ErrUnsupportedEncoding, encoding)
	}
	if r == nil {
		return nil, nil
	}
	raw, err := readLimited(r)
	if err != nil {
		return nil, fmt.Errorf("%w: read body: %w", ingest.ErrMalformed, err)
	}
	if raw == nil {
		return nil, fmt.Errorf("%w: the body is larger than %d bytes", ingest.ErrTooLarge, ingest.MaxBatchBytes)
	}
	if encoding != ingest.EncodingGzip {
		return raw, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: gzip: %w", ingest.ErrMalformed, err)
	}
	body, err := readLimited(zr)
	if err != nil {
		return nil, fmt.Errorf("%w: gzip: %w", ingest.ErrMalformed, err)
	}
	if body == nil {
		return nil, fmt.Errorf("%w: the decompressed body is larger than %d bytes", ingest.ErrTooLarge, ingest.MaxBatchBytes)
	}
	return body, nil
}

// readLimited reads r to the end. It returns nil and no error when r holds
// more than ingest.MaxBatchBytes, without reading further.
func readLimited(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, ingest.MaxBatchBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > ingest.MaxBatchBytes {
		return nil, nil
	}
	if data == nil {
		data = []byte{}
	}
	return data, nil
}

// line is one non-empty line of a batch.
type line struct {
	number int // 1-based
	data   []byte
}

// splitLines splits NDJSON into its non-empty lines, accepting "\n" and
// "\r\n" endings and a missing final newline. Lines of only whitespace are
// skipped and are not events. More than ingest.MaxBatchEvents lines refuse
// the batch.
func splitLines(body []byte) ([]line, error) {
	var lines []line
	for n := 1; len(body) > 0; n++ {
		data, rest, _ := bytes.Cut(body, []byte{'\n'})
		body = rest
		if len(bytes.TrimSpace(data)) == 0 {
			continue
		}
		lines = append(lines, line{number: n, data: bytes.TrimSuffix(data, []byte{'\r'})})
	}
	if len(lines) > ingest.MaxBatchEvents {
		return nil, fmt.Errorf("%w: the batch holds %d events; the limit is %d", ingest.ErrTooLarge, len(lines), ingest.MaxBatchEvents)
	}
	return lines, nil
}

// checkLine parses one line as an event of protocol v1. Beyond
// domain.ParseEvent, it refuses a ts outside years 1970-9999 in UTC: the
// schema checks the year as written, so 9999-12-31T23:59:59-01:00 passes it
// but is year 10000 in UTC, which no store or JSON encoder can hold.
func checkLine(data []byte) (domain.Event, *ingest.LineError) {
	e, err := domain.ParseEvent(data)
	if err != nil {
		var ve *domain.ValidationError
		if errors.As(err, &ve) {
			return domain.Event{}, &ingest.LineError{Field: ve.Field, Reason: ve.Reason}
		}
		return domain.Event{}, &ingest.LineError{Reason: err.Error()}
	}
	if y := e.TS.UTC().Year(); y < domain.MinYear || y > domain.MaxYear {
		return domain.Event{}, &ingest.LineError{Field: "ts", Reason: fmt.Sprintf("must be in years %d to %d in UTC", domain.MinYear, domain.MaxYear)}
	}
	return e, nil
}
