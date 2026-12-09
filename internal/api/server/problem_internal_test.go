package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestErrorIsBadRequestWithDetail(t *testing.T) {
	rec := httptest.NewRecorder()
	requestError(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil), errors.New("bad limit"))
	got := decodeProblem(t, rec)
	if rec.Code != 400 || got.Status != 400 || got.Detail != "bad limit" || got.Title != "Bad Request" {
		t.Errorf("got %d %+v", rec.Code, got)
	}
}

func TestResponseErrorHidesTheError(t *testing.T) {
	rec := httptest.NewRecorder()
	responseError(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil), errors.New("secret dsn"))
	got := decodeProblem(t, rec)
	if rec.Code != 500 || got.Status != 500 || got.Detail != "" {
		t.Errorf("got %d %+v", rec.Code, got)
	}
}

func TestProblemWriterPassesNonErrorsThrough(t *testing.T) {
	for _, tc := range []struct {
		status int
		ct     string
	}{
		{http.StatusOK, "text/plain; charset=utf-8"},
		{http.StatusNotFound, "application/json"},
	} {
		rec := httptest.NewRecorder()
		w := &problemWriter{ResponseWriter: rec}
		w.Header().Set("Content-Type", tc.ct)
		w.WriteHeader(tc.status)
		if _, err := w.Write([]byte("body")); err != nil {
			t.Fatal(err)
		}
		if rec.Code != tc.status || rec.Body.String() != "body" || rec.Header().Get("Content-Type") != tc.ct {
			t.Errorf("%d %s: got %d %q %q", tc.status, tc.ct, rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
	}
}

type failingWriter struct{ *httptest.ResponseRecorder }

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("client gone") }

func TestWriteProblemToleratesAGoneClient(t *testing.T) {
	rec := httptest.NewRecorder()
	writeProblem(failingWriter{rec}, http.StatusNotFound, "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d", rec.Code)
	}
}

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) problem {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != problemContentType {
		t.Errorf("Content-Type = %q", ct)
	}
	var p problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.Type != aboutBlank {
		t.Errorf("type = %q", p.Type)
	}
	return p
}
