package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"

	"github.com/snopoke/gumption/internal/api"
	"github.com/snopoke/gumption/internal/api/gen"
	"github.com/snopoke/gumption/internal/api/server"
)

const specPath = "../../../api/openapi.yaml"

type check struct {
	name string
	err  error
	wait bool // block until ctx is done, then return ctx.Err()
}

func (c check) Name() string { return c.name }

func (c check) Check(ctx context.Context) error {
	if c.wait {
		<-ctx.Done()
		return ctx.Err()
	}
	return c.err
}

var _ api.ReadinessCheck = check{}

// contract validates requests and responses against api/openapi.yaml.
type contract struct {
	doc    *openapi3.T
	router routers.Router
}

func loadContract(t *testing.T) contract {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	doc.Servers = nil // match any host
	r, err := legacy.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	return contract{doc, r}
}

type response struct {
	status int
	header http.Header
	body   []byte
}

// do serves req and, when it names an operation of the spec, checks the
// response against that operation's declared responses.
func (c contract) do(t *testing.T, h http.Handler, req *http.Request) response {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res := response{rec.Code, rec.Header(), rec.Body.Bytes()}
	route, params, err := c.router.FindRoute(req)
	if err != nil {
		return res // no such operation: nothing to validate against
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: req, PathParams: params, Route: route,
			Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
		},
		Status: res.status,
		Header: res.header,
		Body:   io.NopCloser(bytes.NewReader(res.body)),
		Options: &openapi3filter.Options{
			IncludeResponseStatus: true,
			MultiError:            true,
		},
	}
	if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil {
		t.Errorf("%s %s: response breaks the contract: %v\nbody: %s", req.Method, req.URL.Path, err, res.body)
	}
	return res
}

func get(path string) *http.Request {
	return httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil)
}

func decode[T any](t *testing.T, b []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return v
}

func TestHealthz(t *testing.T) {
	c := loadContract(t)
	h := server.New(server.Options{Checks: []api.ReadinessCheck{check{name: "db", err: errors.New("down")}}})
	res := c.do(t, h, get("/healthz"))
	if res.status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (liveness ignores readiness checks)", res.status)
	}
	if got := decode[gen.Health](t, res.body); got.Status != gen.Ok {
		t.Errorf("body = %+v", got)
	}
}

func TestReadyzWithoutChecksIsReady(t *testing.T) {
	c := loadContract(t)
	res := c.do(t, server.New(server.Options{}), get("/readyz"))
	if res.status != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.status)
	}
	got := decode[gen.Readiness](t, res.body)
	if got.Status != gen.Ready || got.Checks == nil || len(got.Checks) != 0 {
		t.Errorf("body = %s, want ready with an empty checks array", res.body)
	}
}

func TestReadyzAllPassing(t *testing.T) {
	c := loadContract(t)
	h := server.New(server.Options{Checks: []api.ReadinessCheck{check{name: "a"}, check{name: "b"}}})
	res := c.do(t, h, get("/readyz"))
	if res.status != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.status)
	}
	got := decode[gen.Readiness](t, res.body)
	want := []gen.CheckResult{{Name: "a", Ok: true}, {Name: "b", Ok: true}}
	if !reflect.DeepEqual(got.Checks, want) {
		t.Errorf("checks = %+v, want %+v", got.Checks, want)
	}
}

func TestReadyzFailingCheck(t *testing.T) {
	c := loadContract(t)
	h := server.New(server.Options{
		Checks:       []api.ReadinessCheck{check{name: "ok"}, check{name: "pg", err: errors.New("connection refused")}, check{name: "slow", wait: true}},
		CheckTimeout: 10 * time.Millisecond,
	})
	res := c.do(t, h, get("/readyz"))
	if res.status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", res.status)
	}
	if ct := res.header.Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type = %q", ct)
	}
	got := decode[gen.ReadinessProblem](t, res.body)
	if got.Status != 503 || got.Type != "about:blank" || got.Title != "Service Unavailable" {
		t.Errorf("problem = %+v", got)
	}
	if got.Detail == nil || *got.Detail != "readiness checks failed" {
		t.Errorf("detail = %v", got.Detail)
	}
	if len(got.Checks) != 3 || !got.Checks[0].Ok || got.Checks[1].Ok || got.Checks[2].Ok {
		t.Fatalf("checks = %+v", got.Checks)
	}
	if d := got.Checks[1].Detail; d == nil || *d != "connection refused" {
		t.Errorf("pg detail = %v", d)
	}
	if d := got.Checks[2].Detail; d == nil || *d != context.DeadlineExceeded.Error() {
		t.Errorf("slow detail = %v, want the timeout", d)
	}
	if got.Checks[0].Detail != nil {
		t.Errorf("a passing check has no detail, got %q", *got.Checks[0].Detail)
	}
}

func TestReadyzOneFailingCheckSaysSo(t *testing.T) {
	c := loadContract(t)
	h := server.New(server.Options{Checks: []api.ReadinessCheck{check{name: "pg", err: errors.New("x")}}})
	got := decode[gen.ReadinessProblem](t, c.do(t, h, get("/readyz")).body)
	if got.Detail == nil || *got.Detail != "a readiness check failed" {
		t.Errorf("detail = %v", got.Detail)
	}
}

func TestDefaultCheckTimeout(t *testing.T) {
	var deadline time.Time
	h := server.New(server.Options{Checks: []api.ReadinessCheck{deadlineCheck{&deadline}}})
	// The deadline is set between start and end, so it lies in
	// [start+timeout, end+timeout] however slow the machine is (monotonic clock).
	start := time.Now()
	h.ServeHTTP(httptest.NewRecorder(), get("/readyz"))
	end := time.Now()
	lo, hi := start.Add(server.DefaultCheckTimeout), end.Add(server.DefaultCheckTimeout)
	if deadline.Before(lo) || deadline.After(hi) {
		t.Errorf("check deadline %v after start, want %v after the request (request took %v)",
			deadline.Sub(start), server.DefaultCheckTimeout, end.Sub(start))
	}
}

type deadlineCheck struct{ got *time.Time }

func (deadlineCheck) Name() string { return "deadline" }

func (d deadlineCheck) Check(ctx context.Context) error {
	*d.got, _ = ctx.Deadline()
	return nil
}

func TestUnknownRoutesAreProblemDetails(t *testing.T) {
	h := server.New(server.Options{})
	for _, tc := range []struct {
		req    *http.Request
		status int
	}{
		{get("/nope"), http.StatusNotFound},
		{get("/api/v1/projects"), http.StatusNotFound},
		{httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/healthz", strings.NewReader("{}")), http.StatusMethodNotAllowed},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, tc.req)
		if rec.Code != tc.status {
			t.Errorf("%s %s: status = %d, want %d", tc.req.Method, tc.req.URL.Path, rec.Code, tc.status)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
			t.Errorf("%s %s: Content-Type = %q", tc.req.Method, tc.req.URL.Path, ct)
		}
		got := decode[gen.Problem](t, rec.Body.Bytes())
		if int(got.Status) != tc.status || got.Type != "about:blank" || got.Title != http.StatusText(tc.status) {
			t.Errorf("%s %s: problem = %+v", tc.req.Method, tc.req.URL.Path, got)
		}
	}
}

func TestMethodNotAllowedKeepsAllowHeader(t *testing.T) {
	rec := httptest.NewRecorder()
	server.New(server.Options{}).ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/readyz", nil))
	if allow := rec.Header().Get("Allow"); !strings.Contains(allow, http.MethodGet) {
		t.Errorf("Allow = %q, want it to list GET", allow)
	}
}

// TestEveryOperationIsServed: the generated interface has one method per
// operation of the spec, so a spec operation without generated code (stale
// output) fails here as well as in `just gen-check`.
func TestEveryOperationIsServed(t *testing.T) {
	c := loadContract(t)
	var ids []string
	for _, item := range c.doc.Paths.Map() {
		for _, op := range item.Operations() {
			ids = append(ids, op.OperationID)
		}
	}
	iface := reflect.TypeFor[gen.StrictServerInterface]()
	if iface.NumMethod() != len(ids) {
		t.Errorf("generated interface has %d methods, spec has %d operations", iface.NumMethod(), len(ids))
	}
	for _, id := range ids {
		name := strings.ToUpper(id[:1]) + id[1:]
		if _, ok := iface.MethodByName(name); !ok {
			t.Errorf("operation %s has no generated method %s", id, name)
		}
	}
}
