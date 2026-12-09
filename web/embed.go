// Package web serves the React SPA that `vite build` writes to web/dist,
// embedded in the binary (docs/design.md -> Modules and boundaries, `web`).
//
// The SPA talks to the server only through the public API; this package
// only serves its static files. It imports the standard library only
// (.go-arch-lint.yml), and only cmd/gumption imports it.
//
// web/dist holds a committed .gitkeep, so the binary builds before the SPA
// is built. Such a binary answers every UI path with 503 and a hint to run
// `just web-build`; the API is unaffected.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:dist
var dist embed.FS

// Handler serves the embedded SPA.
func Handler() http.Handler {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		// fs.Sub fails only on an invalid path; "dist" is a constant.
		panic(err)
	}
	return NewHandler(sub)
}

// Content-Security-Policy for every UI response. The Vite build has no
// inline scripts; inline styles are allowed because React and Radix set
// style attributes.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; " +
	"frame-ancestors 'none'"

// notBuilt is the body served when the binary was built without the SPA.
const notBuilt = "The Gumption web UI is not built into this binary.\n" +
	"Run `just web-build`, then rebuild the binary. The API is available under /api/v1/.\n"

// NewHandler serves the SPA in files (the contents of web/dist):
//
//   - GET and HEAD only; other methods get 405.
//   - A path naming a file serves that file. Files under /assets/ have
//     content hashes in their names and are cached for a year; everything
//     else must be revalidated.
//   - Any other path whose last segment has no file extension is a client
//     route: it gets index.html with 200, and the SPA's router decides.
//   - A missing path with an extension (a stale asset, /robots.txt) gets 404.
func NewHandler(files fs.FS) http.Handler {
	return &handler{files: files}
}

type handler struct {
	files fs.FS
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setSecurityHeaders(w.Header())
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name != "" && h.serveFile(w, r, name) {
		return
	}
	if name != "" && path.Ext(name) != "" {
		http.NotFound(w, r)
		return
	}
	if !h.serveFile(w, r, "index.html") {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, notBuilt, http.StatusServiceUnavailable)
	}
}

// serveFile serves the regular file name and reports whether it exists.
// The ETag is a hash of the content, so a revalidation of an unchanged
// file costs a 304. (Embedded files have no modification time.)
func (h *handler) serveFile(w http.ResponseWriter, r *http.Request, name string) bool {
	info, err := fs.Stat(h.files, name)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	content, err := fs.ReadFile(h.files, name)
	if err != nil {
		return false
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	sum := sha256.Sum256(content)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:16])+`"`)
	http.ServeContent(w, r, info.Name(), time.Time{}, bytes.NewReader(content))
	return true
}

func setSecurityHeaders(h http.Header) {
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Frame-Options", "DENY")
}
