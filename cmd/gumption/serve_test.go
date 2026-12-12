package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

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
	// Valid for the configuration, refused by the pool: a bad pool option.
	t.Setenv("GUMPTION_POSTGRES_DSN", "postgres://127.0.0.1/gumption?pool_max_conns=many")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"serve", "--listen", "127.0.0.1:0"}, &stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if want := "gumption serve: postgres: "; !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr.String(), want)
	}
}

// TestServerOptionsWireAuth: serve's API answers the auth operations with
// the identity service, not 503 (the store here fails every call, so setup
// answers 503 only through the service).
func TestServerOptionsWireAuth(t *testing.T) {
	opts := serverOptions(failingUsers{})
	if opts.Auth == nil {
		t.Fatal("serverOptions has no auth service")
	}
	if _, err := opts.Auth.SignUpOpen(t.Context()); !errors.Is(err, errUsersDown) {
		t.Errorf("SignUpOpen = %v, want the store's error", err)
	}
}

var errUsersDown = errors.New("users down")

// failingUsers is a local.Store whose every call fails.
type failingUsers struct{}

func (failingUsers) AnyUser(context.Context) (bool, error) { return false, errUsersDown }
func (failingUsers) CreateFirstUser(context.Context, string, string, string) (metastore.User, error) {
	return metastore.User{}, errUsersDown
}
func (failingUsers) UserByEmail(context.Context, string) (metastore.User, error) {
	return metastore.User{}, errUsersDown
}
func (failingUsers) CreateSession(context.Context, uuid.UUID, []byte, time.Duration) (metastore.Session, error) {
	return metastore.Session{}, errUsersDown
}
func (failingUsers) ActiveSession(context.Context, []byte) (metastore.Session, metastore.User, error) {
	return metastore.Session{}, metastore.User{}, errUsersDown
}
func (failingUsers) DeleteSession(context.Context, []byte) error { return errUsersDown }
