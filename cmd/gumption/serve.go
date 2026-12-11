package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/snopoke/gumption/internal/api/server"
	"github.com/snopoke/gumption/internal/platform"
	"github.com/snopoke/gumption/web"
)

// runServe loads the configuration, listens on server.listen, and serves
// until the listener fails. It returns the process exit code.
func runServe(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("gumption serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := configFlag(fs)
	fs.String("listen", "", "`address` (host:port) to serve the API and web UI on (overrides server.listen; default "+platform.DefaultConfig().Server.Listen+")")
	if code, ok := parseFlags(fs, args, stderr); !ok {
		return code
	}
	cfg, err := loadConfig(*path, os.Environ(), flagSettings(fs, map[string]string{"listen": "server.listen"}))
	if err != nil {
		logf(stderr, "gumption serve: %v\n", err)
		return 1
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", cfg.Config.Server.Listen)
	if err != nil {
		logf(stderr, "gumption serve: %v\n", err)
		return 1
	}
	return serve(ln, stderr)
}

// serve answers the public API on ln until ln fails or is closed. It has no
// graceful shutdown yet: that needs a supervised goroutine from
// internal/platform, which arrives with the first long-running worker.
func serve(ln net.Listener, stderr io.Writer) int {
	srv := newHTTPServer(routes(server.New(server.Options{}), web.Handler()))
	logf(stderr, "gumption: serving the API and web UI on http://%s\n", ln.Addr())
	err := srv.Serve(ln)
	logf(stderr, "gumption serve: %v\n", err)
	return 1
}

// routes sends the public API's paths to apiHandler and everything else to
// the web UI. The API's paths are fixed by its contract
// (docs/api/conventions.md): resources under /api/ and /ingest/, and the
// probes /healthz and /readyz. Unknown paths under the API prefixes stay
// with the API, which answers them with problem details, so a typo in a
// script never gets the SPA's HTML.
func routes(apiHandler, ui http.Handler) http.Handler {
	mux := http.NewServeMux()
	for _, p := range []string{"/api/", "/ingest/", "/healthz", "/readyz"} {
		mux.Handle(p, apiHandler)
	}
	mux.Handle("/", ui)
	return mux
}

// newHTTPServer sets the timeouts that protect the server from slow clients.
// There is no WriteTimeout: Server-Sent Events responses (docs/design.md ->
// API design) stay open.
func newHTTPServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    1 << 20,
	}
}

// logf writes one diagnostic line to w. A failed write is dropped: w is the
// process's stderr, and nothing is left to report the failure to.
func logf(w io.Writer, format string, args ...any) {
	if _, err := fmt.Fprintf(w, format, args...); err != nil {
		return
	}
}
