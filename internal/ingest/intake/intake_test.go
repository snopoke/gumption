package intake_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/snopoke/gumption/internal/eventstore"
	"github.com/snopoke/gumption/internal/ingest"
	"github.com/snopoke/gumption/internal/ingest/intake"
	"github.com/snopoke/gumption/internal/metastore"
)

const secret = "gum_test_key"

var projectID = uuid.MustParse("0193f0c2-0000-7000-8000-000000000001")

// keys knows one secret; err, when set, is what every lookup returns.
type keys struct{ err error }

func (k keys) AuthenticateIngestKey(_ context.Context, s string) (metastore.IngestKey, error) {
	if k.err != nil {
		return metastore.IngestKey{}, k.err
	}
	if s != secret {
		return metastore.IngestKey{}, fmt.Errorf("%w: ingest key", metastore.ErrNotFound)
	}
	return metastore.IngestKey{ID: uuid.New(), ProjectID: projectID, Name: "test"}, nil
}

// writer records every call; err, when set, fails every call.
type writer struct {
	calls [][]eventstore.ReceivedEvent
	err   error
}

func (w *writer) WriteEvents(_ context.Context, events []eventstore.ReceivedEvent) error {
	w.calls = append(w.calls, events)
	return w.err
}

func (w *writer) events() []eventstore.ReceivedEvent {
	var all []eventstore.ReceivedEvent
	for _, c := range w.calls {
		all = append(all, c...)
	}
	return all
}

var receivedAt = time.Date(2026, 12, 12, 19, 0, 0, 123456789, time.FixedZone("CET", 3600))

func newService(w *writer) *intake.Service {
	return intake.New(keys{}, w, intake.WithClock(func() time.Time { return receivedAt }))
}

// event returns one valid event line whose event_id ends in n.
func event(n int) string {
	return fmt.Sprintf(`{"v":1,"event_id":"0193f0c2-6b1e-7a3c-9f00-%012d","type":"enqueued","ts":"2026-11-25T18:04:11.532Z","task_id":"t-%d","attempt":1,"task_name":"apps.tasks.send"}`, n, n)
}

func gz(t *testing.T, s string) io.Reader {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	if _, err := zw.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return &b
}

func TestOneBadLineNeverFailsTheBatch(t *testing.T) {
	w := &writer{}
	body := strings.Join([]string{
		event(1),
		`{"v":1}`,
		`not json`,
		event(2),
		strings.Replace(event(3), `"attempt":1`, `"attempt":0`, 1),
		event(4),
	}, "\n") + "\n"
	res, err := newService(w).IngestBatch(t.Context(), ingest.Batch{Key: secret, Encoding: "gzip", Body: gz(t, body)})
	if err != nil {
		t.Fatal(err)
	}
	if res.Accepted != 3 {
		t.Errorf("accepted = %d, want 3", res.Accepted)
	}
	wantRejected := []int{2, 3, 5}
	if len(res.Rejected) != len(wantRejected) {
		t.Fatalf("rejected = %+v, want lines %v", res.Rejected, wantRejected)
	}
	for i, le := range res.Rejected {
		if le.Line != wantRejected[i] || le.Reason == "" {
			t.Errorf("rejected[%d] = %+v, want line %d with a reason", i, le, wantRejected[i])
		}
	}
	if f := res.Rejected[0].Field; f != "event_id" {
		t.Errorf("line 2 field = %q, want the first missing required field, event_id", f)
	}
	if f := res.Rejected[1].Field; f != "" {
		t.Errorf("line 3 field = %q, want none (the line is not JSON)", f)
	}
	if f := res.Rejected[2].Field; f != "attempt" {
		t.Errorf("line 5 field = %q, want attempt", f)
	}
	if len(w.calls) != 1 {
		t.Fatalf("writer called %d times, want once per batch", len(w.calls))
	}
	got := w.events()
	if len(got) != 3 {
		t.Fatalf("written %d events, want 3", len(got))
	}
	for i, e := range got {
		if e.ProjectID != projectID {
			t.Errorf("event %d project = %v, want the key's project", i, e.ProjectID)
		}
		if !e.ReceivedAt.Equal(receivedAt) || e.ReceivedAt.Location() != time.UTC {
			t.Errorf("event %d received at %v, want %v in UTC", i, e.ReceivedAt, receivedAt.UTC())
		}
	}
	if got[0].Event.TaskID != "t-1" || got[1].Event.TaskID != "t-2" || got[2].Event.TaskID != "t-4" {
		t.Errorf("written events out of order: %q %q %q", got[0].Event.TaskID, got[1].Event.TaskID, got[2].Event.TaskID)
	}
}

func TestEveryLineBadWritesNothing(t *testing.T) {
	w := &writer{}
	res, err := newService(w).IngestBatch(t.Context(), ingest.Batch{Key: secret, Body: strings.NewReader("{}\n[]\n")})
	if err != nil {
		t.Fatal(err)
	}
	if res.Accepted != 0 || len(res.Rejected) != 2 {
		t.Errorf("result = %+v, want 0 accepted, 2 rejected", res)
	}
	if len(w.calls) != 0 {
		t.Errorf("writer called %d times, want never", len(w.calls))
	}
}

func TestLineEndingsAndEmptyLines(t *testing.T) {
	w := &writer{}
	// CRLF endings, a blank and a whitespace-only line (skipped, but they
	// keep their line numbers), and no final newline.
	body := event(1) + "\r\n\r\n   \t\n" + "{}\r\n" + event(2)
	res, err := newService(w).IngestBatch(t.Context(), ingest.Batch{Key: secret, Encoding: "identity", Body: strings.NewReader(body)})
	if err != nil {
		t.Fatal(err)
	}
	if res.Accepted != 2 {
		t.Errorf("accepted = %d, want 2", res.Accepted)
	}
	if len(res.Rejected) != 1 || res.Rejected[0].Line != 4 {
		t.Errorf("rejected = %+v, want line 4", res.Rejected)
	}
}

func TestEncodingsAreCaseInsensitive(t *testing.T) {
	for _, enc := range []string{"GZIP", "Gzip", "x-gzip", "X-GZIP"} {
		res, err := newService(&writer{}).IngestBatch(t.Context(), ingest.Batch{Key: secret, Encoding: enc, Body: gz(t, event(1))})
		if err != nil || res.Accepted != 1 {
			t.Errorf("%s: accepted %d, err %v", enc, res.Accepted, err)
		}
	}
	res, err := newService(&writer{}).IngestBatch(t.Context(), ingest.Batch{Key: secret, Encoding: "IDENTITY", Body: strings.NewReader(event(1))})
	if err != nil || res.Accepted != 1 {
		t.Errorf("IDENTITY: accepted %d, err %v", res.Accepted, err)
	}
}

func TestEmptyBatch(t *testing.T) {
	for name, body := range map[string]io.Reader{"nil": nil, "empty": strings.NewReader(""), "blank lines": strings.NewReader("\n\n")} {
		t.Run(name, func(t *testing.T) {
			w := &writer{}
			res, err := newService(w).IngestBatch(t.Context(), ingest.Batch{Key: secret, Body: body})
			if err != nil || res.Accepted != 0 || len(res.Rejected) != 0 || len(w.calls) != 0 {
				t.Errorf("result = %+v, %v, writes %d; want an empty result and no write", res, err, len(w.calls))
			}
		})
	}
}

func TestTimestampYearIsCheckedInUTC(t *testing.T) {
	w := &writer{}
	late := strings.Replace(event(1), "2026-11-25T18:04:11.532Z", "9999-12-31T23:59:59-01:00", 1)
	early := strings.Replace(event(2), "2026-11-25T18:04:11.532Z", "1970-01-01T00:00:00+23:59", 1)
	edge := strings.Replace(event(3), "2026-11-25T18:04:11.532Z", "9999-12-31T23:59:59+01:00", 1)
	res, err := newService(w).IngestBatch(t.Context(), ingest.Batch{Key: secret, Body: strings.NewReader(late + "\n" + early + "\n" + edge)})
	if err != nil {
		t.Fatal(err)
	}
	if res.Accepted != 1 {
		t.Errorf("accepted = %d, want 1 (the ts that is in year 9999 in UTC)", res.Accepted)
	}
	want := []ingest.LineError{
		{Line: 1, Field: "ts", Reason: "must be in years 1970 to 9999 in UTC"},
		{Line: 2, Field: "ts", Reason: "must be in years 1970 to 9999 in UTC"},
	}
	if !reflect.DeepEqual(res.Rejected, want) {
		t.Errorf("rejected = %+v, want %+v", res.Rejected, want)
	}
}

func TestAuthentication(t *testing.T) {
	down := errors.New("connection refused")
	cases := []struct {
		name string
		keys keys
		key  string
		want error
	}{
		{"no key", keys{}, "", ingest.ErrUnauthorized},
		{"unknown key", keys{}, "gum_other", ingest.ErrUnauthorized},
		{"metastore down", keys{err: down}, secret, ingest.ErrUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := &writer{}
			_, err := intake.New(c.keys, w).IngestBatch(t.Context(), ingest.Batch{Key: c.key, Body: strings.NewReader(event(1))})
			if !errors.Is(err, c.want) {
				t.Errorf("err = %v, want %v", err, c.want)
			}
			if len(w.calls) != 0 {
				t.Error("an unauthenticated batch was written")
			}
		})
	}
}

func TestRefusedBodies(t *testing.T) {
	cases := []struct {
		name     string
		encoding string
		body     func(t *testing.T) io.Reader
		want     error
	}{
		{"unknown encoding", "br", func(*testing.T) io.Reader { return strings.NewReader(event(1)) }, ingest.ErrUnsupportedEncoding},
		{"not gzip", "gzip", func(*testing.T) io.Reader { return strings.NewReader(event(1)) }, ingest.ErrMalformed},
		{"truncated gzip", "gzip", func(t *testing.T) io.Reader {
			b, err := io.ReadAll(gz(t, event(1)))
			if err != nil {
				t.Fatal(err)
			}
			return bytes.NewReader(b[:len(b)-4])
		}, ingest.ErrMalformed},
		{"read error", "", func(*testing.T) io.Reader { return failingReader{} }, ingest.ErrMalformed},
		{"too many events", "gzip", func(t *testing.T) io.Reader { return gz(t, lines(ingest.MaxBatchEvents+1)) }, ingest.ErrTooLarge},
		{"body over 1 MB", "", func(*testing.T) io.Reader { return bytes.NewReader(padded(ingest.MaxBatchBytes + 1)) }, ingest.ErrTooLarge},
		{"compressed body over 1 MB", "gzip", func(t *testing.T) io.Reader { return bytes.NewReader(incompressible(t, ingest.MaxBatchBytes+1)) }, ingest.ErrTooLarge},
		{"decompressed body over 1 MB", "gzip", func(t *testing.T) io.Reader { return gz(t, string(padded(ingest.MaxBatchBytes+1))) }, ingest.ErrTooLarge},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := &writer{}
			_, err := newService(w).IngestBatch(t.Context(), ingest.Batch{Key: secret, Encoding: c.encoding, Body: c.body(t)})
			if !errors.Is(err, c.want) {
				t.Errorf("err = %v, want %v", err, c.want)
			}
			if len(w.calls) != 0 {
				t.Error("a refused batch was written")
			}
		})
	}
}

func TestBatchAtTheLimits(t *testing.T) {
	w := &writer{}
	res, err := newService(w).IngestBatch(t.Context(), ingest.Batch{Key: secret, Encoding: "gzip", Body: gz(t, lines(ingest.MaxBatchEvents))})
	if err != nil || res.Accepted != ingest.MaxBatchEvents {
		t.Errorf("1,000 events: accepted %d, err %v", res.Accepted, err)
	}
	body := padded(ingest.MaxBatchBytes)
	res, err = newService(w).IngestBatch(t.Context(), ingest.Batch{Key: secret, Body: bytes.NewReader(body)})
	if err != nil || res.Accepted != 1 {
		t.Errorf("1 MB body: accepted %d, err %v", res.Accepted, err)
	}
	res, err = newService(w).IngestBatch(t.Context(), ingest.Batch{Key: secret, Encoding: "gzip", Body: gz(t, string(body))})
	if err != nil || res.Accepted != 1 {
		t.Errorf("1 MB body, gzip: accepted %d, err %v", res.Accepted, err)
	}
}

func TestWriteFailureIsUnavailable(t *testing.T) {
	w := &writer{err: errors.New("clickhouse: timeout")}
	_, err := newService(w).IngestBatch(t.Context(), ingest.Batch{Key: secret, Body: strings.NewReader(event(1))})
	if !errors.Is(err, ingest.ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
}

func TestDefaultClockIsNow(t *testing.T) {
	w := &writer{}
	before := time.Now()
	if _, err := intake.New(keys{}, w).IngestBatch(t.Context(), ingest.Batch{Key: secret, Body: strings.NewReader(event(1))}); err != nil {
		t.Fatal(err)
	}
	got := w.events()[0].ReceivedAt
	if got.Before(before.Add(-time.Second)) || got.After(time.Now().Add(time.Second)) || got.Location() != time.UTC {
		t.Errorf("received at %v, want about now in UTC", got)
	}
}

// lines returns n valid events, one per line.
func lines(n int) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(event(i))
		b.WriteByte('\n')
	}
	return b.String()
}

// padded returns one valid event padded with spaces to exactly size bytes.
func padded(size int) []byte {
	e := event(1)
	return []byte(e + strings.Repeat(" ", size-len(e)))
}

// incompressible returns a gzip stream of at least size bytes.
func incompressible(t *testing.T, size int) []byte {
	t.Helper()
	var b bytes.Buffer
	zw, err := gzip.NewWriterLevel(&b, gzip.NoCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := zw.Write(bytes.Repeat([]byte(" "), size)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }
