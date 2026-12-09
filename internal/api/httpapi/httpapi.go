// Package httpapi implements the server interfaces generated from
// api/openapi.yaml (internal/api/gen) and builds the http.Handler that
// cmd/gumption serves.
//
// Every error the handler writes, including unknown paths, wrong methods and
// undecodable requests, is an RFC 9457 problem-details body
// (application/problem+json), as the contract's conventions require.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/snopoke/gumption/internal/api"
	"github.com/snopoke/gumption/internal/api/gen"
)

// DefaultReadyTimeout bounds GET /readyz when Options.ReadyTimeout is zero.
const DefaultReadyTimeout = 5 * time.Second

// Options configures the handler.
type Options struct {
	// Checks run on every GET /readyz, in order.
	Checks []api.ReadinessCheck
	// ReadyTimeout bounds all checks of one GET /readyz together.
	ReadyTimeout time.Duration
	// Logger receives server-side errors. Nil discards them.
	Logger *slog.Logger
}

// New returns the HTTP handler for the whole API.
func New(opts Options) http.Handler {
	if opts.ReadyTimeout <= 0 {
		opts.ReadyTimeout = DefaultReadyTimeout
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	s := &server{opts: opts}
	strict := gen.NewStrictHandlerWithOptions(s, nil, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  s.requestError,
		ResponseErrorHandlerFunc: s.responseError,
	})
	mux := http.NewServeMux()
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		ErrorHandlerFunc: s.requestError,
	})
	return noSniff(problemFallback(mux))
}

// noSniff stops browsers from guessing a content type other than the one
// each response declares, on every response.
func noSniff(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		h.ServeHTTP(w, r)
	})
}

type server struct {
	opts Options
}

var _ gen.StrictServerInterface = (*server)(nil)

// GetHealthz answers while the process serves HTTP; it checks nothing else.
func (s *server) GetHealthz(context.Context, gen.GetHealthzRequestObject) (gen.GetHealthzResponseObject, error) {
	return gen.GetHealthz200JSONResponse{Status: gen.Ok}, nil
}

// GetReadyz runs every readiness check and reports the failing ones.
func (s *server) GetReadyz(ctx context.Context, _ gen.GetReadyzRequestObject) (gen.GetReadyzResponseObject, error) {
	ctx, cancel := context.WithTimeout(ctx, s.opts.ReadyTimeout)
	defer cancel()
	var failed []gen.ProblemItem
	for _, c := range s.opts.Checks {
		if err := c.Ready(ctx); err != nil {
			name := c.Name()
			s.opts.Logger.WarnContext(ctx, "readiness check failed", "check", name, "error", err)
			// The error text stays in the log: it can name hosts or users.
			failed = append(failed, gen.ProblemItem{Pointer: &name, Detail: "not ready"})
		}
	}
	if len(failed) == 0 {
		return gen.GetReadyz200JSONResponse{Status: gen.Ok}, nil
	}
	p := newProblem(http.StatusServiceUnavailable, "one or more dependencies are not ready")
	p.Errors = &failed
	return gen.GetReadyz503ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(p)}, nil
}

// requestError answers a request the generated code could not decode
// (bad parameter, malformed body).
func (s *server) requestError(w http.ResponseWriter, _ *http.Request, err error) {
	writeProblem(w, newProblem(http.StatusBadRequest, err.Error()))
}

// responseError answers when a handler failed. The cause goes to the log
// only: it can hold internal detail.
func (s *server) responseError(w http.ResponseWriter, r *http.Request, err error) {
	s.opts.Logger.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	writeProblem(w, newProblem(http.StatusInternalServerError, ""))
}

// problemFallback turns the router's own plain-text answers (404 for an
// unknown path, 405 for a known path with another method) into problem
// details, keeping the status and the Allow header. The router's redirect of
// an unclean path ("/x/../healthz" -> "/healthz") comes with the matched
// pattern, so it is served as is.
func problemFallback(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern != "" {
			h.ServeHTTP(w, r)
			return
		}
		rec := &recorder{header: http.Header{}, code: http.StatusOK}
		h.ServeHTTP(rec, r)
		if allow := rec.header.Values("Allow"); len(allow) > 0 {
			w.Header()["Allow"] = allow
		}
		writeProblem(w, newProblem(rec.code, ""))
	})
}

// recorder keeps the status and headers of the router's fallback answer and
// drops its plain-text body.
type recorder struct {
	header http.Header
	code   int
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) Write(b []byte) (int, error) { return len(b), nil }
func (r *recorder) WriteHeader(code int)        { r.code = code }

func newProblem(status int, detail string) gen.Problem {
	p := gen.Problem{
		Type:   "about:blank",
		Title:  http.StatusText(status),
		Status: int32(status), //nolint:gosec // HTTP status codes are 100..599
	}
	if detail != "" {
		p.Detail = &detail
	}
	return p
}

// writeProblem writes p as application/problem+json with p.Status.
func writeProblem(w http.ResponseWriter, p gen.Problem) {
	body, err := json.Marshal(p)
	if err != nil {
		// gen.Problem holds only strings and integers; Marshal cannot fail.
		panic(errors.Join(errors.New("httpapi: marshal problem"), err))
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(int(p.Status))
	if _, err := w.Write(append(body, '\n')); err != nil {
		return // the client went away; the status is already sent
	}
}
