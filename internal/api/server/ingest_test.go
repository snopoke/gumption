package server_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/snopoke/gumption/internal/api/gen"
	"github.com/snopoke/gumption/internal/api/server"
	"github.com/snopoke/gumption/internal/ingest"
)

// fakeIngest records the batch it got and answers with res and err.
type fakeIngest struct {
	got  ingest.Batch
	body string
	res  ingest.Result
	err  error
}

func (f *fakeIngest) IngestBatch(_ context.Context, b ingest.Batch) (ingest.Result, error) {
	f.got = b
	if b.Body != nil {
		data, err := io.ReadAll(b.Body)
		if err != nil {
			return ingest.Result{}, err
		}
		f.body = string(data)
	}
	return f.res, f.err
}

func postEvents(body string, header map[string]string) *http.Request {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/ingest/v1/events", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-ndjson")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	return req
}

func TestPostIngestEventsAccepted(t *testing.T) {
	c := loadContract(t)
	f := &fakeIngest{res: ingest.Result{Accepted: 2, Rejected: []ingest.LineError{
		{Line: 2, Field: "attempt", Reason: "must be at least 1"},
		{Line: 4, Reason: "not a JSON object"},
	}}}
	h := server.New(server.Options{Ingest: f})
	res := c.do(t, h, postEvents("body", map[string]string{"Authorization": "Bearer gum_key", "Content-Encoding": "gzip"}))
	if res.status != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body %s", res.status, res.body)
	}
	if f.got.Key != "gum_key" || f.got.Encoding != "gzip" || f.body != "body" {
		t.Errorf("batch = key %q, encoding %q, body %q", f.got.Key, f.got.Encoding, f.body)
	}
	got := decode[gen.IngestResult](t, res.body)
	field := "attempt"
	want := gen.IngestResult{Accepted: 2, Rejected: 2, Errors: []gen.IngestLineError{
		{Line: 2, Field: &field, Reason: "must be at least 1"},
		{Line: 4, Reason: "not a JSON object"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("result = %+v, want %+v", got, want)
	}
	if strings.Contains(string(res.body), `"field":""`) {
		t.Errorf("an absent field is written as empty: %s", res.body)
	}
}

func TestPostIngestEventsAllAcceptedHasEmptyErrors(t *testing.T) {
	c := loadContract(t)
	h := server.New(server.Options{Ingest: &fakeIngest{res: ingest.Result{Accepted: 3}}})
	res := c.do(t, h, postEvents("", map[string]string{"Authorization": "Bearer k"}))
	if res.status != http.StatusAccepted || !strings.Contains(string(res.body), `"errors":[]`) {
		t.Errorf("status %d, body %s; want 202 with an empty errors array", res.status, res.body)
	}
}

func TestPostIngestEventsBearerToken(t *testing.T) {
	cases := map[string]string{
		"":                "",
		"Bearer abc":      "abc",
		"bearer abc":      "abc",
		"BEARER  abc ":    "abc",
		"Basic dXNlcjpw":  "",
		"Bearer":          "",
		"Token abc":       "",
		"Bearerabc def":   "",
		"Bearer abc def":  "abc def",
		"Bearer \tabc\t ": "abc",
	}
	for header, want := range cases {
		f := &fakeIngest{}
		hdr := map[string]string{}
		if header != "" {
			hdr["Authorization"] = header
		}
		server.New(server.Options{Ingest: f}).ServeHTTP(httptest.NewRecorder(), postEvents("", hdr))
		if f.got.Key != want {
			t.Errorf("Authorization %q: key %q, want %q", header, f.got.Key, want)
		}
	}
}

func TestPostIngestEventsErrors(t *testing.T) {
	cases := []struct {
		err        error
		status     int
		detail     string // substring of the detail
		hideDetail string // must not appear in the body
	}{
		{fmt.Errorf("%w: secret cause", ingest.ErrUnauthorized), http.StatusUnauthorized, "Authorization: Bearer", "secret cause"},
		{fmt.Errorf("%w: \"br\"", ingest.ErrUnsupportedEncoding), http.StatusUnsupportedMediaType, `\"br\"`, ""},
		{fmt.Errorf("%w: 1001 events", ingest.ErrTooLarge), http.StatusRequestEntityTooLarge, "1001 events", ""},
		{fmt.Errorf("%w: gzip: invalid header", ingest.ErrMalformed), http.StatusBadRequest, "invalid header", ""},
		{fmt.Errorf("%w: dial tcp 10.0.0.5:5432", ingest.ErrUnavailable), http.StatusServiceUnavailable, "resend it later", "10.0.0.5"},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			c := loadContract(t)
			h := server.New(server.Options{Ingest: &fakeIngest{err: tc.err}})
			res := c.do(t, h, postEvents("x", map[string]string{"Authorization": "Bearer k"}))
			if res.status != tc.status {
				t.Fatalf("status = %d, want %d", res.status, tc.status)
			}
			if ct := res.header.Get("Content-Type"); ct != "application/problem+json" {
				t.Errorf("Content-Type = %q", ct)
			}
			got := decode[gen.Problem](t, res.body)
			if int(got.Status) != tc.status || got.Type != "about:blank" || got.Title != http.StatusText(tc.status) {
				t.Errorf("problem = %+v", got)
			}
			if got.Detail == nil || !strings.Contains(string(res.body), tc.detail) {
				t.Errorf("body %s lacks %q", res.body, tc.detail)
			}
			if tc.hideDetail != "" && strings.Contains(string(res.body), tc.hideDetail) {
				t.Errorf("body %s shows the internal cause %q", res.body, tc.hideDetail)
			}
			if tc.status == http.StatusUnauthorized && res.header.Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("WWW-Authenticate = %q, want Bearer", res.header.Get("WWW-Authenticate"))
			}
		})
	}
}

// An error that is none of ingest's is a bug: the server's handler-failure
// answer (500, no detail; docs/api/conventions.md -> Errors), which no
// operation declares.
func TestPostIngestEventsUnexpectedErrorIs500(t *testing.T) {
	h := server.New(server.Options{Ingest: &fakeIngest{err: errors.New("boom at 10.0.0.5")}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, postEvents("x", nil))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Errorf("status %d, body %s; want 500 without the error text", rec.Code, rec.Body)
	}
}

func TestPostIngestEventsWithoutServiceIs503(t *testing.T) {
	c := loadContract(t)
	res := c.do(t, server.New(server.Options{}), postEvents("x", nil))
	if res.status != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", res.status)
	}
}

func TestPostIngestEventsPassesUnknownEncodingToTheService(t *testing.T) {
	f := &fakeIngest{err: ingest.ErrUnsupportedEncoding}
	rec := httptest.NewRecorder()
	server.New(server.Options{Ingest: f}).ServeHTTP(rec, postEvents("x", map[string]string{"Content-Encoding": "br"}))
	if f.got.Encoding != "br" || rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("encoding %q, status %d; want br and 415", f.got.Encoding, rec.Code)
	}
}
