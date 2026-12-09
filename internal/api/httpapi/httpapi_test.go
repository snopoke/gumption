package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/snopoke/gumption/internal/api"
	"github.com/snopoke/gumption/internal/api/gen"
	"github.com/snopoke/gumption/internal/api/httpapi"
)

type check struct {
	name string
	err  error
	wait bool // block until ctx is done, then return ctx.Err()
}

func (c check) Name() string { return c.name }

func (c check) Ready(ctx context.Context) error {
	if c.wait {
		<-ctx.Done()
		return ctx.Err()
	}
	return c.err
}

func do(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, nil))
	return rec
}

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) gen.Problem {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type = %q, want application/problem+json", ct)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	var p gen.Problem
	dec := json.NewDecoder(rec.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	if int(p.Status) != rec.Code {
		t.Errorf("problem status %d != HTTP status %d", p.Status, rec.Code)
	}
	if p.Type != "about:blank" || p.Title != http.StatusText(rec.Code) {
		t.Errorf("problem type/title = %q/%q", p.Type, p.Title)
	}
	return p
}

func TestHealthzIsAlwaysOK(t *testing.T) {
	h := httpapi.New(httpapi.Options{Checks: []api.ReadinessCheck{check{name: "db", err: errors.New("down")}}})
	rec := do(t, h, http.MethodGet, "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"status":"ok"}` {
		t.Errorf("body = %s", got)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
}

func TestReadyzWithoutChecksIsOK(t *testing.T) {
	rec := do(t, httpapi.New(httpapi.Options{}), http.MethodGet, "/readyz")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

func TestReadyzNamesFailingChecks(t *testing.T) {
	var logs bytes.Buffer
	h := httpapi.New(httpapi.Options{
		Checks: []api.ReadinessCheck{
			check{name: "clickhouse", err: errors.New("dial tcp 10.0.0.1:9000: secret-host refused")},
			check{name: "postgres"},
			check{name: "slow", wait: true},
		},
		ReadyTimeout: 20 * time.Millisecond,
		Logger:       slog.New(slog.NewTextHandler(&logs, nil)),
	})
	rec := do(t, h, http.MethodGet, "/readyz")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	p := decodeProblem(t, rec)
	if p.Errors == nil {
		t.Fatal("problem has no errors")
	}
	var names []string
	for _, e := range *p.Errors {
		if e.Pointer == nil {
			t.Fatalf("error item without pointer: %+v", e)
		}
		names = append(names, *e.Pointer)
		if strings.Contains(e.Detail, "secret-host") {
			t.Errorf("check error leaked into the response: %q", e.Detail)
		}
	}
	if got := strings.Join(names, ","); got != "clickhouse,slow" {
		t.Errorf("failing checks = %s, want clickhouse,slow", got)
	}
	if !strings.Contains(logs.String(), "secret-host") || !strings.Contains(logs.String(), "check=slow") {
		t.Errorf("log does not record the causes: %s", logs.String())
	}
}

// deadlineCheck records the deadline its context carries.
type deadlineCheck struct{ deadline *time.Time }

func (deadlineCheck) Name() string { return "deadline" }

func (c deadlineCheck) Ready(ctx context.Context) error {
	d, ok := ctx.Deadline()
	if !ok {
		return errors.New("no deadline")
	}
	*c.deadline = d
	return nil
}

func TestReadyzDefaultTimeout(t *testing.T) {
	var deadline time.Time
	h := httpapi.New(httpapi.Options{Checks: []api.ReadinessCheck{deadlineCheck{&deadline}}})
	start := time.Now()
	rec := do(t, h, http.MethodGet, "/readyz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := deadline.Sub(start); got < httpapi.DefaultReadyTimeout-time.Second || got > httpapi.DefaultReadyTimeout+time.Second {
		t.Errorf("check deadline %v after the request, want about %v", got, httpapi.DefaultReadyTimeout)
	}
}

func TestRouterErrorsAreProblems(t *testing.T) {
	h := httpapi.New(httpapi.Options{})
	t.Run("unknown path", func(t *testing.T) {
		rec := do(t, h, http.MethodGet, "/api/v1/nope")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
		decodeProblem(t, rec)
	})
	t.Run("wrong method", func(t *testing.T) {
		rec := do(t, h, http.MethodPost, "/healthz")
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want 405", rec.Code)
		}
		decodeProblem(t, rec)
		if allow := rec.Header().Get("Allow"); !strings.Contains(allow, http.MethodGet) {
			t.Errorf("Allow = %q, want it to list GET", allow)
		}
	})
	t.Run("unclean path redirects", func(t *testing.T) {
		rec := do(t, h, http.MethodGet, "/x/../healthz")
		if rec.Code < 300 || rec.Code > 399 || rec.Header().Get("Location") != "/healthz" {
			t.Fatalf("got %d Location=%q", rec.Code, rec.Header().Get("Location"))
		}
	})
}

func TestHeadIsServedLikeGet(t *testing.T) {
	rec := do(t, httpapi.New(httpapi.Options{}), http.MethodHead, "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}
