package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/snopoke/gumption/cmd/gumption/sim"
	"github.com/snopoke/gumption/internal/domain"
)

func compileEventSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	file, err := filepath.Abs(filepath.Join("..", "..", "schema", "event.v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat() // the schema's description assumes date-time assertion
	s, err := c.Compile(file)
	if err != nil {
		t.Fatalf("compile schema: %v", err)
	}
	return s
}

// TestSimWritesSchemaValidNDJSON is the feature's first verification step:
// `gumption sim --out=- --rate=100 --duration=5s` writes NDJSON whose every
// line validates against schema/event.v1.json (and the Go validator).
func TestSimWritesSchemaValidNDJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"sim", "--out=-", "--rate=100", "--duration=5s"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d, stderr %q", code, stderr.String())
	}
	schema := compileEventSchema(t)
	sc := bufio.NewScanner(&stdout)
	sc.Buffer(nil, 1<<20)
	lines := 0
	for sc.Scan() {
		lines++
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(sc.Bytes()))
		if err != nil {
			t.Fatalf("line %d is not JSON: %v", lines, err)
		}
		if err := schema.Validate(v); err != nil {
			t.Fatalf("line %d fails the schema: %v\n%s", lines, err, sc.Text())
		}
		if _, err := domain.ParseEvent(sc.Bytes()); err != nil {
			t.Fatalf("line %d fails ParseEvent: %v", lines, err)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	// About 100 runs a second for 5 seconds, two or more events each.
	if lines < 800 {
		t.Errorf("%d lines, want at least 800", lines)
	}
	if !strings.Contains(stderr.String(), "seed ") {
		t.Errorf("stderr %q does not report the random seed", stderr.String())
	}
}

func TestSimSeedAndStartAreReproducible(t *testing.T) {
	args := []string{"sim", "--rate=50", "--duration=3s", "--seed=12", "--start=2026-12-01T10:00:00Z"}
	var a, b, errs bytes.Buffer
	if run(args, &a, &errs) != 0 || run(args, &b, &errs) != 0 {
		t.Fatalf("sim failed: %s", errs.String())
	}
	if a.Len() == 0 || !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("the same --seed and --start wrote different output")
	}
	if !strings.Contains(a.String(), `"ts":"2026-12-01T10:00:0`) {
		t.Error("events do not start at --start")
	}
}

func TestSimProfileFile(t *testing.T) {
	var printed, errs bytes.Buffer
	if code := run([]string{"sim", "--print-profile"}, &printed, &errs); code != 0 {
		t.Fatalf("--print-profile: exit %d, %s", code, errs.String())
	}
	p, err := sim.LoadProfile(printed.Bytes())
	if err != nil {
		t.Fatalf("the printed profile does not load: %v", err)
	}
	p.TaskTypes = p.TaskTypes[:1]
	p.TaskTypes[0].Name = "custom.tasks.only_one"
	p.TaskTypes[0].FailureRate = 1
	p.TaskTypes[0].RetryRate = 0
	dir := t.TempDir()
	profile := filepath.Join(dir, "profile.json")
	writeJSON(t, profile, p)
	out := filepath.Join(dir, "events.ndjson")
	if code := run([]string{"sim", "--profile=" + profile, "--out=" + out, "--duration=2s", "--seed=1"}, io.Discard, &errs); code != 0 {
		t.Fatalf("sim --profile: exit %d, %s", code, errs.String())
	}
	data, err := os.ReadFile(out) //nolint:gosec // the test's own temporary file
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), `"type":"failed"`) == 0 || strings.Contains(string(data), `"type":"succeeded"`) {
		t.Error("a task type with failure_rate 1 did not fail every run")
	}
	if strings.Count(string(data), `"task_name":"custom.tasks.only_one"`) != strings.Count(string(data), "\n") {
		t.Error("events name a task type the profile does not have")
	}
}

func TestSimPostsToURL(t *testing.T) {
	var events int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ingest/v1/events" || r.Header.Get("Authorization") != "Bearer env-key" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		zr, err := gzip.NewReader(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(zr)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		events += bytes.Count(body, []byte("\n"))
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	t.Setenv(simIngestKeyEnv, "env-key")
	var stdout, stderr bytes.Buffer
	code := run([]string{"sim", "--url=" + srv.URL + "/ingest/v1/events", "--duration=2s", "--seed=3"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	if stdout.Len() != 0 || events == 0 || !strings.Contains(stderr.String(), "events") {
		t.Fatalf("stdout %d bytes, %d events posted, stderr %q", stdout.Len(), events, stderr.String())
	}
	code = run([]string{"sim", "--url=" + srv.URL + "/wrong", "--duration=1s"}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "400") {
		t.Fatalf("a rejected POST: exit %d, stderr %q", code, stderr.String())
	}
}

func TestSimFlagErrors(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantErr  string
	}{
		{"help", []string{"-h"}, 0, "-rate"},
		{"unknown flag", []string{"--bogus"}, 2, "bogus"},
		{"argument", []string{"extra"}, 2, `unexpected argument "extra"`},
		{"out and url", []string{"--out=-", "--url=http://x"}, 2, "exclusive"},
		{"bad url", []string{"--url=ftp://x", "--duration=1s"}, 1, "http or https"},
		{"bad start", []string{"--start=yesterday"}, 1, "--start"},
		{"early start", []string{"--start=1970-01-01T00:00:00Z"}, 1, "1971"},
		{"long duration", []string{"--duration=1000000h"}, 1, "100 years"},
		{"zero rate", []string{"--rate=0"}, 1, "rate"},
		{"missing profile", []string{"--profile=/does/not/exist.json"}, 1, "exist.json"},
		{"bad out", []string{"--out=/does/not/exist/events.ndjson", "--duration=1s"}, 1, "exist"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(append([]string{"sim"}, tt.args...), &stdout, &stderr)
			if code != tt.wantCode || !strings.Contains(stderr.String(), tt.wantErr) {
				t.Fatalf("exit %d, stderr %q; want %d and %q", code, stderr.String(), tt.wantCode, tt.wantErr)
			}
		})
	}
}

func TestSimOptionsDefaultStart(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	o, err := simOptions(simFlags{duration: time.Minute, rate: 1}, now)
	if err != nil || !o.Start.Equal(now.Add(-time.Minute)) {
		t.Fatalf("backfill start = %v, %v; want the minute before now", o.Start, err)
	}
	o, err = simOptions(simFlags{duration: time.Minute, rate: 1, realtime: true}, now)
	if err != nil || !o.Start.Equal(now) {
		t.Fatalf("realtime start = %v, %v; want now", o.Start, err)
	}
}

func writeJSON(t *testing.T, path string, p sim.Profile) {
	t.Helper()
	var buf bytes.Buffer
	if err := printProfile(p, &buf); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}
