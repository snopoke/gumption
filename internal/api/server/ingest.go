package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/snopoke/gumption/internal/api/gen"
	"github.com/snopoke/gumption/internal/ingest"
)

// authorizationKey is the context key of the request's Authorization header.
type authorizationKey struct{}

// withAuthorization is a strict middleware that passes the Authorization
// header to the operations, which the generated code does not bind.
func withAuthorization(f gen.StrictHandlerFunc, _ string) gen.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, req any) (any, error) {
		return f(context.WithValue(ctx, authorizationKey{}, r.Header.Get("Authorization")), w, r, req)
	}
}

// bearerToken returns the token of an `Authorization: Bearer <token>`
// header in ctx (the scheme is case-insensitive, RFC 9110), or "".
func bearerToken(ctx context.Context) string {
	h, ok := ctx.Value(authorizationKey{}).(string)
	if !ok {
		return ""
	}
	scheme, token, found := strings.Cut(h, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// PostIngestEvents takes a batch of events (docs/design.md -> Wire
// protocol) and maps the ingest service's result and errors to the
// contract's responses.
func (o *operations) PostIngestEvents(ctx context.Context, req gen.PostIngestEventsRequestObject) (gen.PostIngestEventsResponseObject, error) {
	if o.opts.Ingest == nil {
		return gen.PostIngestEvents503ApplicationProblemPlusJSONResponse(newProblem(http.StatusServiceUnavailable, "ingest is not configured on this server")), nil
	}
	b := ingest.Batch{Key: bearerToken(ctx), Body: req.Body}
	if req.Params.ContentEncoding != nil {
		b.Encoding = string(*req.Params.ContentEncoding)
	}
	res, err := o.opts.Ingest.IngestBatch(ctx, b)
	if err != nil {
		return ingestError(err)
	}
	out := gen.PostIngestEvents202JSONResponse{
		Accepted: int32(res.Accepted),      //nolint:gosec // G115: at most ingest.MaxBatchEvents
		Rejected: int32(len(res.Rejected)), //nolint:gosec // G115: at most ingest.MaxBatchEvents
		Errors:   make([]gen.IngestLineError, 0, len(res.Rejected)),
	}
	for _, le := range res.Rejected {
		e := gen.IngestLineError{Line: int32(le.Line), Reason: le.Reason} //nolint:gosec // G115: a line number of a 1 MB body
		if le.Field != "" {
			e.Field = &le.Field
		}
		out.Errors = append(out.Errors, e)
	}
	return out, nil
}

// ingestError maps an error that refused a whole batch to its response.
// Only the client errors show the error text: it says what was wrong with
// the request. Unauthorized and unavailable causes may hold internals.
func ingestError(err error) (gen.PostIngestEventsResponseObject, error) {
	switch {
	case errors.Is(err, ingest.ErrUnauthorized):
		challenge := "Bearer"
		return gen.PostIngestEvents401ApplicationProblemPlusJSONResponse{
			Body:    newProblem(http.StatusUnauthorized, "a valid ingest key is required: Authorization: Bearer <ingest key>"),
			Headers: gen.PostIngestEvents401ResponseHeaders{WWWAuthenticate: &challenge},
		}, nil
	case errors.Is(err, ingest.ErrUnsupportedEncoding):
		return gen.PostIngestEvents415ApplicationProblemPlusJSONResponse(newProblem(http.StatusUnsupportedMediaType, err.Error())), nil
	case errors.Is(err, ingest.ErrTooLarge):
		return gen.PostIngestEvents413ApplicationProblemPlusJSONResponse(newProblem(http.StatusRequestEntityTooLarge, err.Error())), nil
	case errors.Is(err, ingest.ErrMalformed):
		return gen.PostIngestEvents400ApplicationProblemPlusJSONResponse(newProblem(http.StatusBadRequest, err.Error())), nil
	case errors.Is(err, ingest.ErrUnavailable):
		return gen.PostIngestEvents503ApplicationProblemPlusJSONResponse(newProblem(http.StatusServiceUnavailable, "the batch could not be stored now; resend it later")), nil
	default:
		return nil, err
	}
}

// newProblem returns an about:blank problem with a detail.
func newProblem(status int, detail string) gen.Problem {
	return gen.Problem{Type: aboutBlank, Title: http.StatusText(status), Status: int32(status), Detail: &detail} //nolint:gosec // G115: an HTTP status
}
