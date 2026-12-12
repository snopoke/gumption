package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/snopoke/gumption/internal/identity"
)

// TestUnlistedOperationIsRefused: an operation served without a route entry
// answers 500 instead of running unchecked.
func TestUnlistedOperationIsRefused(t *testing.T) {
	mux := http.NewServeMux()
	ran := false
	mux.HandleFunc("GET /api/v1/unlisted", func(http.ResponseWriter, *http.Request) { ran = true })
	rec := httptest.NewRecorder()
	authenticate(mux, nil).ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/unlisted", nil))
	if rec.Code != http.StatusInternalServerError || ran {
		t.Errorf("status = %d, handler ran = %v; want 500 without running it", rec.Code, ran)
	}
}

// TestContextWithoutAuthentication: a handler reached without the
// middleware sees an anonymous principal and no session token.
func TestContextWithoutAuthentication(t *testing.T) {
	ctx := context.Background()
	if p := principalFrom(ctx); p.Authenticated() {
		t.Errorf("principal = %+v, want anonymous", p)
	}
	if tok := sessionTokenFrom(ctx); tok != "" {
		t.Errorf("token = %q, want none", tok)
	}
	if err := identity.Authorize(principalFrom(ctx), identity.ActionSessionRead, [16]byte{}); err == nil {
		t.Error("an anonymous principal was authorised")
	}
}
