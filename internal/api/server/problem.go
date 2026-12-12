package server

import (
	"encoding/json"
	"net/http"
	"strings"
)

// aboutBlank is the RFC 9457 problem type for a problem that means no more
// than its HTTP status.
const aboutBlank = "about:blank"

// problemContentType is the media type of RFC 9457 problem details.
const problemContentType = "application/problem+json"

// problem is the RFC 9457 body this package writes for errors that have no
// operation-specific response in api/openapi.yaml (#/components/schemas/Problem).
type problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
}

func writeProblem(w http.ResponseWriter, status int, detail string) {
	body, err := json.Marshal(problem{Type: aboutBlank, Title: http.StatusText(status), Status: status, Detail: detail})
	if err != nil {
		// Cannot happen: every field is a string or an int.
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", problemContentType)
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		// The client has gone and the status is sent: nothing left to do.
		return
	}
}

// requestError answers a request the generated code could not decode.
func requestError(w http.ResponseWriter, _ *http.Request, err error) {
	writeProblem(w, http.StatusBadRequest, err.Error())
}

// responseError answers when a handler returned an error or its response
// could not be written. The error text is not shown: it may hold internals.
func responseError(w http.ResponseWriter, _ *http.Request, _ error) {
	writeProblem(w, http.StatusInternalServerError, "")
}

// problemFallback sends requests that match a route to next, and turns the
// plain-text errors net/http.ServeMux writes for a request that matches no
// route (404, 405) into problem details.
func problemFallback(mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern != "" {
			next.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(&problemWriter{ResponseWriter: w}, r)
	})
}

// problemWriter replaces a plain-text error body with problem details and
// passes everything else through unchanged.
type problemWriter struct {
	http.ResponseWriter
	replaced bool
}

func (p *problemWriter) WriteHeader(status int) {
	ct := p.Header().Get("Content-Type")
	if status < http.StatusBadRequest || !strings.HasPrefix(ct, "text/plain") {
		p.ResponseWriter.WriteHeader(status)
		return
	}
	p.replaced = true
	p.Header().Del("Content-Length")
	writeProblem(p.ResponseWriter, status, "")
}

func (p *problemWriter) Write(b []byte) (int, error) {
	if p.replaced {
		return len(b), nil
	}
	return p.ResponseWriter.Write(b)
}
