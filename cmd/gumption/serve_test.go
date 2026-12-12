package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/snopoke/gumption/internal/api/server"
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
