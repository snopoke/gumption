package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/snopoke/gumption/internal/api/gen"
)

// No operation has parameters or can fail yet, so the error hooks the
// generated code calls are exercised directly.

func TestRequestErrorIs400Problem(t *testing.T) {
	s := &server{opts: Options{Logger: slog.New(slog.DiscardHandler)}}
	rec := httptest.NewRecorder()
	s.requestError(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), errors.New("limit: not an integer"))
	p := problemOf(t, rec, http.StatusBadRequest)
	if p.Detail == nil || *p.Detail != "limit: not an integer" {
		t.Errorf("detail = %v", p.Detail)
	}
}

func TestResponseErrorHidesCause(t *testing.T) {
	var logs bytes.Buffer
	s := &server{opts: Options{Logger: slog.New(slog.NewTextHandler(&logs, nil))}}
	rec := httptest.NewRecorder()
	s.responseError(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil), errors.New("pq: password authentication failed"))
	p := problemOf(t, rec, http.StatusInternalServerError)
	if p.Detail != nil {
		t.Errorf("detail = %q, want none", *p.Detail)
	}
	if strings.Contains(rec.Body.String(), "password") {
		t.Errorf("cause leaked: %s", rec.Body.String())
	}
	if !strings.Contains(logs.String(), "password authentication failed") || !strings.Contains(logs.String(), "path=/readyz") {
		t.Errorf("log = %s", logs.String())
	}
}

func problemOf(t *testing.T, rec *httptest.ResponseRecorder, status int) gen.Problem {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d", rec.Code, status)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	var p gen.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if int(p.Status) != status || p.Title != http.StatusText(status) || p.Type != "about:blank" {
		t.Errorf("problem = %+v", p)
	}
	return p
}
