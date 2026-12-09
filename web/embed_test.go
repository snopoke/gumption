package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const indexHTML = `<!doctype html><title>Gumption</title><div id="root"></div>`

func built() fstest.MapFS {
	return fstest.MapFS{
		".gitkeep":              {Data: nil},
		"index.html":            {Data: []byte(indexHTML)},
		"favicon.svg":           {Data: []byte("<svg/>")},
		"assets/index-AbC12.js": {Data: []byte("console.log(1)")},
		"assets/index-AbC12.css": {
			Data: []byte("body{}"),
		},
	}
}

func get(t *testing.T, h http.Handler, method, target string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, nil)
	for k, v := range header {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestServesFiles(t *testing.T) {
	h := NewHandler(built())
	cases := []struct {
		target, body, contentType, cache string
	}{
		{"/", indexHTML, "text/html; charset=utf-8", "no-cache"},
		{"/index.html", indexHTML, "text/html; charset=utf-8", "no-cache"},
		{"/favicon.svg", "<svg/>", "image/svg+xml", "no-cache"},
		{"/assets/index-AbC12.js", "console.log(1)", "text/javascript; charset=utf-8", "public, max-age=31536000, immutable"},
		{"/assets/index-AbC12.css", "body{}", "text/css; charset=utf-8", "public, max-age=31536000, immutable"},
	}
	for _, c := range cases {
		rec := get(t, h, http.MethodGet, c.target, nil)
		if rec.Code != http.StatusOK || rec.Body.String() != c.body {
			t.Errorf("GET %s: %d %q, want 200 %q", c.target, rec.Code, rec.Body.String(), c.body)
		}
		if got := rec.Header().Get("Content-Type"); got != c.contentType {
			t.Errorf("GET %s: Content-Type %q, want %q", c.target, got, c.contentType)
		}
		if got := rec.Header().Get("Cache-Control"); got != c.cache {
			t.Errorf("GET %s: Cache-Control %q, want %q", c.target, got, c.cache)
		}
	}
}

func TestClientRoutesGetIndex(t *testing.T) {
	h := NewHandler(built())
	for _, target := range []string{"/projects", "/projects/acme/runs", "/assets", "/a/../b", "/x?y=z.js", "/v1.2/settings"} {
		rec := get(t, h, http.MethodGet, target, nil)
		if rec.Code != http.StatusOK || rec.Body.String() != indexHTML {
			t.Errorf("GET %s: %d %q, want index.html", target, rec.Code, rec.Body.String())
		}
	}
}

func TestMissingFilesAre404(t *testing.T) {
	h := NewHandler(built())
	for _, target := range []string{"/assets/index-old.js", "/robots.txt", "/../../go.mod", "/settings.json"} {
		if rec := get(t, h, http.MethodGet, target, nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d, want 404", target, rec.Code)
		}
	}
}

func TestOnlyGetAndHead(t *testing.T) {
	h := NewHandler(built())
	if rec := get(t, h, http.MethodHead, "/", nil); rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD /: %d with %d body bytes, want 200 and none", rec.Code, rec.Body.Len())
	}
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		rec := get(t, h, m, "/", nil)
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s /: %d Allow=%q, want 405 Allow=\"GET, HEAD\"", m, rec.Code, rec.Header().Get("Allow"))
		}
	}
}

func TestRevalidationByETag(t *testing.T) {
	h := NewHandler(built())
	first := get(t, h, http.MethodGet, "/", nil)
	etag := first.Header().Get("ETag")
	if !strings.HasPrefix(etag, `"`) || len(etag) != 34 {
		t.Fatalf("ETag %q, want a quoted 32-hex-digit hash", etag)
	}
	again := get(t, h, http.MethodGet, "/projects", http.Header{"If-None-Match": {etag}})
	if again.Code != http.StatusNotModified {
		t.Errorf("GET /projects with If-None-Match: %d, want 304", again.Code)
	}
}

// wantCSP is spelled out, not read from the constant, so a loosened policy
// (an 'unsafe-inline' script, a third-party connect-src) fails here.
const wantCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; " +
	"base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	h := NewHandler(built())
	for _, target := range []string{"/", "/assets/index-AbC12.js", "/missing.js"} {
		hd := get(t, h, http.MethodGet, target, nil).Header()
		if hd.Get("Content-Security-Policy") != wantCSP ||
			hd.Get("X-Content-Type-Options") != "nosniff" || hd.Get("X-Frame-Options") != "DENY" ||
			hd.Get("Referrer-Policy") != "same-origin" {
			t.Errorf("GET %s: missing security headers: %v", target, hd)
		}
	}
}

func TestNotBuilt(t *testing.T) {
	h := NewHandler(fstest.MapFS{".gitkeep": {Data: nil}})
	for _, target := range []string{"/", "/projects"} {
		rec := get(t, h, http.MethodGet, target, nil)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "just web-build") {
			t.Errorf("GET %s: %d %q, want 503 naming just web-build", target, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("GET %s: Cache-Control %q, want no-store", target, got)
		}
	}
}

// The embedded tree serves either the built SPA or the not-built page;
// which one depends on whether `just web-build` ran before `go test`.
func TestEmbeddedHandler(t *testing.T) {
	rec := get(t, Handler(), http.MethodGet, "/", nil)
	switch rec.Code {
	case http.StatusOK:
		if !strings.Contains(rec.Body.String(), `<div id="root">`) {
			t.Errorf("GET /: 200 without the SPA root element: %q", rec.Body.String())
		}
	case http.StatusServiceUnavailable:
	default:
		t.Errorf("GET /: %d, want 200 (built) or 503 (not built)", rec.Code)
	}
}
