package sim

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Sink receives NDJSON lines (without the newline).
type Sink interface {
	Write(ctx context.Context, line []byte) error
	Flush(ctx context.Context) error
}

// Pacing makes Stream wait for each event's timestamp before sending it, so
// the events arrive as a live system would send them.
type Pacing struct {
	Now   func() time.Time
	Sleep func(ctx context.Context, d time.Duration) error
}

// FlushInterval is how long a paced Stream lets events wait in its sink: it
// flushes before a wait when the last flush is this old or the wait is this
// long, so a receiver sees events within about FlushInterval of their time
// without getting one request per event (SDKs flush every 2 s too).
const FlushInterval = 2 * time.Second

// StopFlushTimeout bounds the last flush after ctx is done, so an
// interrupted run still delivers what it has buffered.
const StopFlushTimeout = 5 * time.Second

// pendingCounter is a sink that can say how many written events it has not
// delivered yet.
type pendingCounter interface{ Pending() int }

// Stream sends every event of g to sink, then flushes it. Once ctx is done
// it stops between events, flushes what the sink holds (with a fresh
// timeout, since ctx is cancelled), and returns ctx's error, so the output
// ends on a complete line. The count is of the events the sink delivered.
func Stream(ctx context.Context, g *Generator, sink Sink, pacing *Pacing) (int, error) {
	n, err := stream(ctx, g, sink, pacing)
	if err == nil {
		err = sink.Flush(ctx)
	} else if ctx.Err() != nil {
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), StopFlushTimeout)
		err = errors.Join(err, sink.Flush(fctx))
		cancel()
	}
	if pc, ok := sink.(pendingCounter); ok {
		n -= pc.Pending()
	}
	return n, err
}

// stream writes the events to sink without the final flush; n counts the
// events written.
func stream(ctx context.Context, g *Generator, sink Sink, pacing *Pacing) (int, error) {
	n := 0
	var lastFlush time.Time
	if pacing != nil {
		lastFlush = pacing.Now()
	}
	for {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		ev, ok := g.Next()
		if !ok {
			return n, nil
		}
		if pacing != nil {
			var err error
			if lastFlush, err = pace(ctx, sink, pacing, ev.TS, lastFlush); err != nil {
				return n, err
			}
		}
		line, err := MarshalEvent(ev)
		if err != nil {
			return n, err
		}
		if err := sink.Write(ctx, line); err != nil {
			return n, err
		}
		n++
	}
}

// pace waits until ts, flushing first when the sink has held events for
// FlushInterval or the wait is that long. It returns the last flush time.
func pace(ctx context.Context, sink Sink, p *Pacing, ts, lastFlush time.Time) (time.Time, error) {
	now := p.Now()
	d := ts.Sub(now)
	if d <= 0 {
		return lastFlush, nil
	}
	if d >= FlushInterval || now.Sub(lastFlush) >= FlushInterval {
		if err := sink.Flush(ctx); err != nil {
			return lastFlush, err
		}
		lastFlush = now
	}
	return lastFlush, p.Sleep(ctx, d)
}

// WriterSink writes NDJSON to an io.Writer.
type WriterSink struct{ w *bufio.Writer }

// NewWriterSink returns a sink that writes one line per event to w.
func NewWriterSink(w io.Writer) *WriterSink { return &WriterSink{w: bufio.NewWriter(w)} }

// Write buffers one line.
func (s *WriterSink) Write(_ context.Context, line []byte) error {
	if _, err := s.w.Write(line); err != nil {
		return err
	}
	return s.w.WriteByte('\n')
}

// Flush writes the buffered lines out.
func (s *WriterSink) Flush(context.Context) error { return s.w.Flush() }

// Batch limits of the ingest endpoint (docs/design.md -> Wire protocol): at
// most 1,000 events or 1 MB per request. The sink keeps the uncompressed
// body within 1 MB, so the request is within it however it is measured.
const (
	MaxBatchEvents = 1000
	MaxBatchBytes  = 1 << 20
)

// HTTPSink posts batches of events to an ingest URL as gzip-compressed
// NDJSON, authenticated by an ingest key.
type HTTPSink struct {
	URL    string
	Key    string
	Client *http.Client
	buf    bytes.Buffer
	count  int

	// Accepted and Rejected add up the counts of the 202 answers
	// (POST /ingest/v1/events). An answer without them adds nothing.
	Accepted, Rejected int
}

// Write adds a line to the batch, sending the batch first if the line would
// not fit in it.
func (s *HTTPSink) Write(ctx context.Context, line []byte) error {
	if len(line)+1 > MaxBatchBytes {
		return fmt.Errorf("an event of %d bytes is larger than a batch", len(line))
	}
	if s.count == MaxBatchEvents || s.buf.Len()+len(line)+1 > MaxBatchBytes {
		if err := s.Flush(ctx); err != nil {
			return err
		}
	}
	s.buf.Write(line)
	s.buf.WriteByte('\n')
	s.count++
	return nil
}

// Pending returns how many written events have not been sent.
func (s *HTTPSink) Pending() int { return s.count }

// Flush sends the pending batch, if any.
func (s *HTTPSink) Flush(ctx context.Context) error {
	if s.count == 0 {
		return nil
	}
	var body bytes.Buffer
	zw := gzip.NewWriter(&body)
	if _, err := zw.Write(s.buf.Bytes()); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-ndjson")
	req.Header.Set("Content-Encoding", "gzip")
	if s.Key != "" {
		req.Header.Set("Authorization", "Bearer "+s.Key)
	}
	if err := s.send(req); err != nil {
		return err
	}
	s.buf.Reset()
	s.count = 0
	return nil
}

// send does one request and turns a non-2xx answer into an error.
func (s *HTTPSink) send(req *http.Request) (err error) {
	resp, err := s.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		s.addCounts(resp.Body)
		return nil
	}
	snippet, readErr := io.ReadAll(io.LimitReader(resp.Body, 512))
	if readErr != nil {
		snippet = nil // the status alone says what went wrong
	}
	return fmt.Errorf("POST %s: %s: %s", req.URL.Redacted(), resp.Status, bytes.TrimSpace(snippet))
}

// addCounts adds the accepted and rejected counts of an ingest answer. A
// body that is not an ingest result (another server, a proxy) is ignored:
// the counts are a report, and the batch was taken.
func (s *HTTPSink) addCounts(body io.Reader) {
	var res struct {
		Accepted *int `json:"accepted"`
		Rejected *int `json:"rejected"`
	}
	if err := json.NewDecoder(io.LimitReader(body, MaxBatchBytes)).Decode(&res); err != nil || res.Accepted == nil || res.Rejected == nil {
		return
	}
	s.Accepted += *res.Accepted
	s.Rejected += *res.Rejected
}
