// Package server builds the HTTP handler of the public API: the generated
// strict server (internal/api/gen) wired to this module's implementations
// of its operations. It is an implementation of the api module; only
// internal/api and cmd/gumption may import it (ADR 0002).
package server

import (
	"context"
	"net/http"
	"time"

	"github.com/snopoke/gumption/internal/api"
	"github.com/snopoke/gumption/internal/api/gen"
	"github.com/snopoke/gumption/internal/identity"
)

// DefaultCheckTimeout bounds each readiness check when Options.CheckTimeout
// is zero.
const DefaultCheckTimeout = 2 * time.Second

// Options configures the handler.
type Options struct {
	// Checks run on every GET /readyz, one after another, in this order.
	Checks []api.ReadinessCheck
	// CheckTimeout bounds each check; zero means DefaultCheckTimeout.
	CheckTimeout time.Duration
	// Auth signs users up, logs them in and authenticates requests; nil
	// answers 503 to the auth operations and 401 to every operation that
	// needs a session.
	Auth identity.Service
}

// New returns the handler for every operation in api/openapi.yaml. Every
// operation is authenticated and authorised before it runs (authenticate).
// Requests that match no operation, and errors the generated code reports,
// are answered with RFC 9457 problem details.
func New(opts Options) http.Handler {
	if opts.CheckTimeout <= 0 {
		opts.CheckTimeout = DefaultCheckTimeout
	}
	strict := gen.NewStrictHandlerWithOptions(&operations{opts: opts}, nil, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  requestError,
		ResponseErrorHandlerFunc: responseError,
	})
	mux := http.NewServeMux()
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		ErrorHandlerFunc: requestError,
	})
	return problemFallback(mux, authenticate(mux, opts.Auth))
}

// operations implements gen.StrictServerInterface.
type operations struct {
	opts Options
}

var _ gen.StrictServerInterface = (*operations)(nil)

// GetHealthz answers the liveness probe: the process serves HTTP.
func (*operations) GetHealthz(context.Context, gen.GetHealthzRequestObject) (gen.GetHealthzResponseObject, error) {
	return gen.GetHealthz200JSONResponse{Status: gen.Ok}, nil
}

// GetReadyz runs every readiness check and answers 503 if any fails.
func (o *operations) GetReadyz(ctx context.Context, _ gen.GetReadyzRequestObject) (gen.GetReadyzResponseObject, error) {
	results := make([]gen.CheckResult, 0, len(o.opts.Checks))
	failed := 0
	for _, c := range o.opts.Checks {
		r := runCheck(ctx, c, o.opts.CheckTimeout)
		if !r.Ok {
			failed++
		}
		results = append(results, r)
	}
	if failed == 0 {
		return gen.GetReadyz200JSONResponse{Status: gen.Ready, Checks: results}, nil
	}
	detail := "a readiness check failed"
	if failed > 1 {
		detail = "readiness checks failed"
	}
	return gen.GetReadyz503ApplicationProblemPlusJSONResponse{
		Type:   aboutBlank,
		Title:  http.StatusText(http.StatusServiceUnavailable),
		Status: http.StatusServiceUnavailable,
		Detail: &detail,
		Checks: results,
	}, nil
}

func runCheck(ctx context.Context, c api.ReadinessCheck, timeout time.Duration) gen.CheckResult {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	r := gen.CheckResult{Name: c.Name(), Ok: true}
	if err := c.Check(ctx); err != nil {
		msg := err.Error()
		r.Ok, r.Detail = false, &msg
	}
	return r
}
