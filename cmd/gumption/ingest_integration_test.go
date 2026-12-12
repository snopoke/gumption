//go:build integration

package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/snopoke/gumption/internal/api/server"
	"github.com/snopoke/gumption/internal/eventstore"
	"github.com/snopoke/gumption/internal/metastore"
	"github.com/snopoke/gumption/internal/metastore/postgres"
	"github.com/snopoke/gumption/internal/metastore/postgres/pgtest"
	"github.com/snopoke/gumption/schema"
	"github.com/snopoke/gumption/web"
)

// recordedEvents is an eventstore.EventWriter that keeps every event.
type recordedEvents struct {
	mu     sync.Mutex
	events []eventstore.ReceivedEvent
}

func (r *recordedEvents) WriteEvents(_ context.Context, events []eventstore.ReceivedEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, events...)
	return nil
}

func (r *recordedEvents) all() []eventstore.ReceivedEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]eventstore.ReceivedEvent(nil), r.events...)
}

// ingestFixture is a server wired as `gumption serve` wires it, with ingest
// keys in a real PostgreSQL and a recording event writer.
type ingestFixture struct {
	store   *postgres.Store
	project metastore.Project
	key     metastore.NewIngestKey
	events  *recordedEvents
	url     string
}

func newIngestFixture(t *testing.T) ingestFixture {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	pg, err := pgtest.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if stopErr := pg.Stop(); stopErr != nil {
			t.Error(stopErr)
		}
	})
	pool, err := postgres.Open(ctx, pg.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, migErr := postgres.Migrate(ctx, pool, schema.Postgres()); migErr != nil {
		t.Fatal(migErr)
	}
	f := ingestFixture{store: postgres.NewStore(pool), events: &recordedEvents{}}
	if f.project, err = f.store.CreateProject(ctx, "sim", "Sim"); err != nil {
		t.Fatal(err)
	}
	if f.key, err = f.store.CreateIngestKey(ctx, f.project.ID, "sim"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(routes(server.New(apiOptions(f.store, f.events)), web.Handler()))
	t.Cleanup(srv.Close)
	f.url = srv.URL + "/ingest/v1/events"
	return f
}

// TestIngestTakesSimOutput posts `gumption sim` output to
// POST /ingest/v1/events and checks the counts: every simulated event is
// accepted and written once, in order, for the key's project, with the
// receive time. Then it checks a bad line, an unknown key, and a revoked key.
func TestIngestTakesSimOutput(t *testing.T) {
	f := newIngestFixture(t)
	simArgs := []string{"--duration", "2m", "--rate", "20", "--seed", "7", "--start", "2026-12-01T10:00:00Z"}
	before := time.Now()
	var stdout, stderr bytes.Buffer
	if code := run(append([]string{"sim", "--url", f.url, "--key", f.key.Secret}, simArgs...), &stdout, &stderr); code != 0 {
		t.Fatalf("sim --url: exit %d, stderr %q", code, stderr.String())
	}
	after := time.Now()
	m := regexp.MustCompile(`(\d+) events, seed 7`).FindStringSubmatch(stderr.String())
	if m == nil {
		t.Fatalf("sim stderr %q lacks the event count", stderr.String())
	}
	if want := "ingest accepted " + m[1] + ", rejected 0\n"; !strings.Contains(stderr.String(), want) {
		t.Errorf("sim stderr %q lacks %q", stderr.String(), want)
	}
	// The same flags to stdout give the events that were sent.
	var ndjson bytes.Buffer
	if code := run(append([]string{"sim"}, simArgs...), &ndjson, io.Discard); code != 0 {
		t.Fatalf("sim to stdout: exit %d", code)
	}
	sent := strings.Split(strings.TrimSuffix(ndjson.String(), "\n"), "\n")
	if strconv.Itoa(len(sent)) != m[1] || len(sent) <= 1000 {
		t.Fatalf("sim output %d lines, reported %s; the test needs more than one batch", len(sent), m[1])
	}
	f.checkWritten(t, sent, before, after)
	f.checkBadLinesAndKeys(t, sent)
}

// checkWritten checks that the written events are the sent lines, in
// order, for the key's project, received between before and after.
func (f ingestFixture) checkWritten(t *testing.T, sent []string, before, after time.Time) {
	t.Helper()
	got := f.events.all()
	if len(got) != len(sent) {
		t.Fatalf("written %d events, sent %d", len(got), len(sent))
	}
	for i, e := range got {
		if e.ProjectID != f.project.ID {
			t.Fatalf("event %d: project %v, want %v", i, e.ProjectID, f.project.ID)
		}
		if e.ReceivedAt.Before(before) || e.ReceivedAt.After(after) || e.ReceivedAt.Location() != time.UTC {
			t.Fatalf("event %d: received at %v, want between %v and %v in UTC", i, e.ReceivedAt, before, after)
		}
		var line struct {
			EventID string `json:"event_id"`
		}
		if err := json.Unmarshal([]byte(sent[i]), &line); err != nil {
			t.Fatal(err)
		}
		if e.Event.EventID != line.EventID {
			t.Fatalf("event %d: %s, want %s (sim order)", i, e.Event.EventID, line.EventID)
		}
	}
}

// checkBadLinesAndKeys posts a batch with bad lines (the good ones are
// accepted, each bad one is listed), then with an unknown and a revoked
// key (401, nothing written).
func (f ingestFixture) checkBadLinesAndKeys(t *testing.T, sent []string) {
	t.Helper()
	batch := sent[0] + "\n" + `{"v":2}` + "\n" + sent[1] + "\n" + "garbage\n"
	status, body := post(t, f.url, f.key.Secret, batch)
	if status != http.StatusAccepted {
		t.Fatalf("mixed batch: status %d, body %s", status, body)
	}
	var res struct {
		Accepted, Rejected int
		Errors             []struct{ Line int }
	}
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatal(err)
	}
	if res.Accepted != 2 || res.Rejected != 2 || len(res.Errors) != 2 || res.Errors[0].Line != 2 || res.Errors[1].Line != 4 {
		t.Errorf("mixed batch: %s, want 2 accepted and lines 2 and 4 rejected", body)
	}

	written := len(f.events.all())
	if status, body := post(t, f.url, "gum_not_a_real_key", sent[0]); status != http.StatusUnauthorized {
		t.Errorf("unknown key: status %d, body %s", status, body)
	}
	if err := f.store.RevokeIngestKey(t.Context(), f.project.ID, f.key.ID); err != nil {
		t.Fatal(err)
	}
	if status, body := post(t, f.url, f.key.Secret, sent[0]); status != http.StatusUnauthorized {
		t.Errorf("revoked key: status %d, body %s", status, body)
	}
	if len(f.events.all()) != written {
		t.Error("a batch with a bad key was written")
	}
}

// post sends body gzip-compressed with key and returns the status and body.
func post(t *testing.T, url, key, body string) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("Content-Type", "application/x-ndjson")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}
