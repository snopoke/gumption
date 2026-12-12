package sim_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/snopoke/gumption/cmd/gumption/sim"
	"github.com/snopoke/gumption/internal/domain"
)

// ingestRecorder is a fake ingest endpoint that keeps every batch.
type ingestRecorder struct {
	mu      sync.Mutex
	batches [][]string
	status  int
	plain   bool // answer 202 without the ingest result body
	t       *testing.T
}

func (r *ingestRecorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	check := func(name, got, want string) {
		if got != want {
			r.t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	check("method", req.Method, http.MethodPost)
	check("Authorization", req.Header.Get("Authorization"), "Bearer key-123")
	check("Content-Encoding", req.Header.Get("Content-Encoding"), "gzip")
	check("Content-Type", req.Header.Get("Content-Type"), "application/x-ndjson")
	zr, err := gzip.NewReader(req.Body)
	if err != nil {
		r.t.Errorf("body is not gzip: %v", err)
		return
	}
	body, err := io.ReadAll(zr)
	if err != nil {
		r.t.Errorf("read body: %v", err)
		return
	}
	if len(body) > sim.MaxBatchBytes {
		r.t.Errorf("batch of %d bytes, more than %d", len(body), sim.MaxBatchBytes)
	}
	lines := strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
	r.mu.Lock()
	r.batches = append(r.batches, lines)
	r.mu.Unlock()
	if r.status != 0 {
		http.Error(w, "nope", r.status)
		return
	}
	if r.plain {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	// Like the real endpoint: every line but the first is accepted.
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	if _, err := fmt.Fprintf(w, `{"accepted":%d,"rejected":1,"errors":[{"line":1,"reason":"test"}]}`, len(lines)-1); err != nil {
		r.t.Error(err)
	}
}

func TestHTTPSinkPostsBatches(t *testing.T) {
	rec := &ingestRecorder{t: t}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	g, err := sim.New(sim.DefaultProfile(), sim.Options{Start: testStart, Duration: 10 * time.Second, Rate: 100, Seed: 2})
	if err != nil {
		t.Fatal(err)
	}
	sink := &sim.HTTPSink{URL: srv.URL + "/ingest/v1/events", Key: "key-123", Client: srv.Client()}
	n, err := sim.Stream(context.Background(), g, sink, nil)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	want := ndjson(t, sim.DefaultProfile(), sim.Options{Start: testStart, Duration: 10 * time.Second, Rate: 100, Seed: 2})
	var got []string
	for i, b := range rec.batches {
		if len(b) > sim.MaxBatchEvents {
			t.Errorf("batch %d holds %d events", i, len(b))
		}
		got = append(got, b...)
	}
	if len(rec.batches) < 2 || len(got) != n {
		t.Fatalf("%d batches with %d events, want at least 2 batches with %d", len(rec.batches), len(got), n)
	}
	if strings.Join(got, "\n")+"\n" != string(want) {
		t.Error("the posted events differ from the NDJSON output")
	}
	if sink.Accepted != n-len(rec.batches) || sink.Rejected != len(rec.batches) {
		t.Errorf("counts accepted %d, rejected %d; want the sums of the answers, %d and %d", sink.Accepted, sink.Rejected, n-len(rec.batches), len(rec.batches))
	}
}

func TestHTTPSinkIgnoresAnswersWithoutCounts(t *testing.T) {
	rec := &ingestRecorder{t: t, plain: true}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	sink := &sim.HTTPSink{URL: srv.URL, Key: "key-123", Client: srv.Client()}
	if err := sink.Write(context.Background(), []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err := sink.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sink.Accepted != 0 || sink.Rejected != 0 {
		t.Errorf("counts %d, %d from an answer without them", sink.Accepted, sink.Rejected)
	}
}

func TestHTTPSinkSplitsLargeBatchesByBytes(t *testing.T) {
	rec := &ingestRecorder{t: t}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	sink := &sim.HTTPSink{URL: srv.URL, Key: "key-123", Client: srv.Client()}
	line := bytes.Repeat([]byte("x"), 300_000)
	for range 7 {
		if err := sink.Write(context.Background(), line); err != nil {
			t.Fatal(err)
		}
	}
	if err := sink.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rec.batches) != 3 { // 3 + 3 + 1 lines of 300 kB
		t.Errorf("%d batches, want 3", len(rec.batches))
	}
	if err := sink.Write(context.Background(), make([]byte, sim.MaxBatchBytes)); err == nil {
		t.Error("an event larger than a batch was accepted")
	}
}

func TestHTTPSinkReportsRejection(t *testing.T) {
	rec := &ingestRecorder{t: t, status: http.StatusUnauthorized}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	sink := &sim.HTTPSink{URL: srv.URL, Key: "key-123", Client: srv.Client()}
	if err := sink.Write(context.Background(), []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	err := sink.Flush(context.Background())
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("Flush error %v, want the 401 and the body", err)
	}
}

// fakeClock is a pacing clock that moves only when Stream sleeps.
type fakeClock struct {
	now    time.Time
	sleeps []time.Duration
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) Sleep(_ context.Context, d time.Duration) error {
	c.sleeps = append(c.sleeps, d)
	c.now = c.now.Add(d)
	return nil
}

// flushCounter records when each flush happened.
type flushCounter struct {
	clock   *fakeClock
	flushes []time.Time
}

func (f *flushCounter) Write(context.Context, []byte) error { return nil }
func (f *flushCounter) Flush(context.Context) error {
	if f.clock != nil {
		f.flushes = append(f.flushes, f.clock.now)
	}
	return nil
}

func TestStreamPacesEventsToTheirTimestamps(t *testing.T) {
	o := sim.Options{Start: testStart, Duration: 5 * time.Second, Rate: 5, Seed: 4}
	events := generate(t, oneTaskProfile(), o)
	g, err := sim.New(oneTaskProfile(), o)
	if err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{now: testStart}
	sink := &flushCounter{clock: clock}
	n, err := sim.Stream(context.Background(), g, sink, &sim.Pacing{Now: clock.Now, Sleep: clock.Sleep})
	if err != nil || n != len(events) {
		t.Fatalf("Stream = %d, %v; want %d events", n, err, len(events))
	}
	if !clock.now.Equal(events[len(events)-1].TS) {
		t.Errorf("clock ends at %v, want the last event's time %v", clock.now, events[len(events)-1].TS)
	}
	// Events are batched (fewer flushes than waits), but none waits in the
	// sink much longer than FlushInterval: a wait shorter than the interval
	// follows a flush that was due at most one interval earlier.
	if len(sink.flushes) < 2 || len(sink.flushes) >= len(clock.sleeps) {
		t.Errorf("%d flushes for %d sleeps, want batching with at least 2 flushes", len(sink.flushes), len(clock.sleeps))
	}
	for i := 1; i < len(sink.flushes); i++ {
		if gap := sink.flushes[i].Sub(sink.flushes[i-1]); gap >= 2*sim.FlushInterval {
			t.Errorf("flushes %d and %d are %v apart, want under %v", i-1, i, gap, 2*sim.FlushInterval)
		}
	}
}

func TestStreamStopsWhenSleepFails(t *testing.T) {
	g, err := sim.New(oneTaskProfile(), sim.Options{Start: testStart.Add(time.Hour), Duration: time.Second, Rate: 5, Seed: 4})
	if err != nil {
		t.Fatal(err)
	}
	stop := errors.New("interrupted")
	pacing := &sim.Pacing{
		Now:   func() time.Time { return testStart },
		Sleep: func(context.Context, time.Duration) error { return stop },
	}
	if _, err := sim.Stream(context.Background(), g, &flushCounter{}, pacing); !errors.Is(err, stop) {
		t.Fatalf("Stream error %v, want %v", err, stop)
	}
}

func TestStreamStopsWhenContextIsDone(t *testing.T) {
	g, err := sim.New(sim.DefaultProfile(), sim.Options{Start: testStart, Duration: 10 * time.Hour, Rate: 10_000, Seed: 4})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var buf bytes.Buffer
	n, err := sim.Stream(ctx, g, sim.NewWriterSink(&buf), nil)
	if !errors.Is(err, context.Canceled) || n != 0 {
		t.Fatalf("Stream = %d, %v; want 0 events and context.Canceled", n, err)
	}
}

// cancelAfter is a sink that cancels its context after `after` writes, as
// an interrupt in the middle of a run would.
type cancelAfter struct {
	sim.Sink
	after  int
	cancel context.CancelFunc
}

func (c *cancelAfter) Write(ctx context.Context, line []byte) error {
	if err := c.Sink.Write(ctx, line); err != nil {
		return err
	}
	if c.after--; c.after == 0 {
		c.cancel()
	}
	return nil
}

func (c *cancelAfter) Pending() int {
	if pc, ok := c.Sink.(interface{ Pending() int }); ok {
		return pc.Pending()
	}
	return 0
}

func TestStreamInterruptedLeavesCompleteLines(t *testing.T) {
	g, err := sim.New(sim.DefaultProfile(), sim.Options{Start: testStart, Duration: time.Hour, Rate: 1000, Seed: 4})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var buf bytes.Buffer
	n, err := sim.Stream(ctx, g, &cancelAfter{Sink: sim.NewWriterSink(&buf), after: 2500, cancel: cancel}, nil)
	if !errors.Is(err, context.Canceled) || n != 2500 {
		t.Fatalf("Stream = %d, %v; want 2500 events and context.Canceled", n, err)
	}
	if buf.Len() < 64<<10 || !bytes.HasSuffix(buf.Bytes(), []byte("\n")) {
		t.Fatalf("%d bytes written, want well over a bufio buffer, ending in a newline", buf.Len())
	}
	lines := bytes.Split(bytes.TrimSuffix(buf.Bytes(), []byte("\n")), []byte("\n"))
	for i, line := range lines {
		if _, err := domain.ParseEvent(line); err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
	}
	if len(lines) != n {
		t.Fatalf("%d lines, Stream reported %d", len(lines), n)
	}
}

func TestStreamInterruptedSendsThePendingBatch(t *testing.T) {
	rec := &ingestRecorder{t: t}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	g, err := sim.New(sim.DefaultProfile(), sim.Options{Start: testStart, Duration: time.Hour, Rate: 1000, Seed: 4})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sink := &cancelAfter{Sink: &sim.HTTPSink{URL: srv.URL, Key: "key-123", Client: srv.Client()}, after: 1500, cancel: cancel}
	n, err := sim.Stream(ctx, g, sink, nil)
	if !errors.Is(err, context.Canceled) || n != 1500 {
		t.Fatalf("Stream = %d, %v; want 1500 events and context.Canceled", n, err)
	}
	if got := len(rec.batches); got != 2 || len(rec.batches[0])+len(rec.batches[1]) != 1500 {
		t.Fatalf("%d batches received, want 1000 + 500 events", got)
	}
}

func TestStreamCountsOnlyDeliveredEvents(t *testing.T) {
	rec := &ingestRecorder{t: t, status: http.StatusServiceUnavailable}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	g, err := sim.New(sim.DefaultProfile(), sim.Options{Start: testStart, Duration: 5 * time.Second, Rate: 10, Seed: 4})
	if err != nil {
		t.Fatal(err)
	}
	n, err := sim.Stream(context.Background(), g, &sim.HTTPSink{URL: srv.URL, Key: "key-123", Client: srv.Client()}, nil)
	if err == nil || n != 0 {
		t.Fatalf("Stream = %d, %v; want 0 delivered and the 503", n, err)
	}
}

func TestMarshalEventParsesBack(t *testing.T) {
	var buf bytes.Buffer
	buf.Write(ndjson(t, sim.DefaultProfile(), sim.Options{Start: testStart, Duration: 30 * time.Second, Rate: 50, Seed: 8}))
	events := generate(t, sim.DefaultProfile(), sim.Options{Start: testStart, Duration: 30 * time.Second, Rate: 50, Seed: 8})
	sc := bufio.NewScanner(&buf)
	i := 0
	for sc.Scan() {
		got, err := domain.ParseEvent(sc.Bytes())
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		want := events[i]
		if got.EventID != want.EventID || !got.TS.Equal(want.TS.Truncate(time.Microsecond)) || got.Type != want.Type {
			t.Fatalf("line %d parses to %+v, want %+v", i+1, got, want)
		}
		i++
	}
	if i != len(events) {
		t.Fatalf("%d lines, want %d", i, len(events))
	}
}
