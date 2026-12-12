package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/snopoke/gumption/internal/api/server"
	"github.com/snopoke/gumption/internal/metastore"
)

// syncBuffer is a bytes.Buffer safe for the serving goroutine and the test.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestServeAnswersHealthz(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var stderr syncBuffer
	done := make(chan int)
	go func() { done <- serve(ln, server.Options{}, &stderr) }()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+ln.Addr().String()+"/healthz", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); cerr != nil {
		t.Fatal(cerr)
	}
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", res.StatusCode)
	}
	var got struct{ Status string }
	if err := json.Unmarshal(body, &got); err != nil || got.Status != "ok" {
		t.Errorf("body = %s (%v)", body, err)
	}

	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != 1 {
		t.Errorf("exit code after the listener closed = %d, want 1", code)
	}
	out := stderr.String()
	if !strings.Contains(out, "serving the API and web UI on http://"+ln.Addr().String()) {
		t.Errorf("stderr = %q, want the listen address", out)
	}
	if !strings.Contains(out, net.ErrClosed.Error()) {
		t.Errorf("stderr = %q, want the reason serving stopped", out)
	}
}

func TestRunServeFlags(t *testing.T) {
	clearConfigEnv(t)
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStderr string
	}{
		{"help", []string{"serve", "-h"}, 0, "-listen address"},
		{"unknown flag", []string{"serve", "--nope"}, 2, "flag provided but not defined: -nope"},
		{"extra argument", []string{"serve", "now"}, 2, `unexpected argument "now"`},
		{"bad address", []string{"serve", "--listen", "not-an-address"}, 1, `--listen: server.listen: "not-an-address" is not a host:port address`},
		{"bad config file", []string{"serve", "--config", "testdata/missing.yaml"}, 1, "gumption serve: configuration file: open testdata/missing.yaml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestRunServeReportsListenFailure(t *testing.T) {
	clearConfigEnv(t)
	busy, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := busy.Close(); err != nil {
			t.Error(err)
		}
	}()
	// The address comes from the environment; the flag would override it.
	t.Setenv("GUMPTION_SERVER_LISTEN", busy.Addr().String())
	var stdout, stderr bytes.Buffer
	if code := run([]string{"serve"}, &stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if want := "gumption serve: listen tcp " + busy.Addr().String(); !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr.String(), want)
	}
}

func TestHTTPServerHasTimeouts(t *testing.T) {
	s := newHTTPServer(http.NotFoundHandler())
	if s.ReadHeaderTimeout <= 0 || s.ReadTimeout <= 0 || s.IdleTimeout <= 0 {
		t.Errorf("timeouts unset: %+v", s)
	}
}

func TestRoutesSplitAPIFromUI(t *testing.T) {
	named := func(name string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if _, err := io.WriteString(w, name); err != nil {
				t.Error(err)
			}
		})
	}
	h := routes(named("api"), named("ui"))
	tests := map[string]string{
		"/api/v1/projects":  "api",
		"/api/v2/anything":  "api",
		"/api/":             "api",
		"/ingest/v1/events": "api",
		"/healthz":          "api",
		"/readyz":           "api",
		"/":                 "ui",
		"/projects/acme":    "ui",
		"/healthz/extra":    "ui",
		"/apis":             "ui",
		"/assets/index.js":  "ui",
	}
	for target, want := range tests {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Body.String(); got != want {
			t.Errorf("GET %s went to %q, want %q", target, got, want)
		}
	}
}

func TestRunServeReportsBadPostgresDSN(t *testing.T) {
	clearConfigEnv(t)
	// Valid for the configuration, refused by the driver.
	t.Setenv("GUMPTION_POSTGRES_DSN", "postgres://u:p@127.0.0.1/db?sslmode=bogus")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"serve", "--listen", "127.0.0.1:0"}, &stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "gumption serve: postgres: ") || strings.Contains(stderr.String(), "u:p@") {
		t.Errorf("stderr = %q, want the postgres error without the password", stderr.String())
	}
}

// fakeKeys accepts one secret, for project 0193f0c2-0000-7000-8000-000000000001.
type fakeKeys struct{}

func (fakeKeys) AuthenticateIngestKey(_ context.Context, secret string) (metastore.IngestKey, error) {
	if secret != "gum_ok" {
		return metastore.IngestKey{}, metastore.ErrNotFound
	}
	return metastore.IngestKey{ProjectID: uuid.MustParse("0193f0c2-0000-7000-8000-000000000001")}, nil
}

// TestServeWiresIngest posts through the handler serve builds: the key is
// checked and droppedEvents takes the batch.
func TestServeWiresIngest(t *testing.T) {
	h := routes(server.New(apiOptions(fakeKeys{}, droppedEvents{})), http.NotFoundHandler())
	line := `{"v":1,"event_id":"0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a77","type":"enqueued","ts":"2026-11-25T18:04:11Z","task_id":"t","attempt":1,"task_name":"a.b"}`
	for key, want := range map[string]string{
		"gum_ok":  `{"accepted":1,"errors":[],"rejected":0}`,
		"gum_bad": `"status":401`,
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/ingest/v1/events", strings.NewReader(line+"\n"))
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("key %s: status %d, body %s; want %s", key, rec.Code, rec.Body, want)
		}
	}
}
