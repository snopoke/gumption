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
	"github.com/snopoke/gumption/internal/eventstore"
	"github.com/snopoke/gumption/internal/ingest/intake"
	"github.com/snopoke/gumption/internal/metastore/postgres"
	"github.com/snopoke/gumption/internal/platform"
	"github.com/snopoke/gumption/web"
)

// runServe loads the configuration, listens on server.listen, and serves
// until the listener fails. It returns the process exit code. PostgreSQL
// (postgres.dsn) is connected on first use, so the server starts, and
// answers its probes, before the database is reachable.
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
	ctx := context.Background()
	pool, err := postgres.OpenLazy(ctx, cfg.Config.Postgres.DSN)
	if err != nil {
		logf(stderr, "gumption serve: %v\n", err)
		return 1
	}
	defer pool.Close()
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Config.Server.Listen)
	if err != nil {
		logf(stderr, "gumption serve: %v\n", err)
		return 1
	}
	return serve(ln, apiOptions(postgres.NewStore(pool), droppedEvents{}), stderr)
}

// apiOptions wires the API's services: ingest authenticates keys with keys
// and writes accepted events to events.
func apiOptions(keys intake.KeyAuthenticator, events eventstore.EventWriter) server.Options {
	return server.Options{Ingest: intake.New(keys, events)}
}

// droppedEvents is the event writer of serve until the ClickHouse writer
// exists (m1-004): it accepts every event and stores none, so SDKs and
// `gumption sim` can already exercise the ingest endpoint.
type droppedEvents struct{}

func (droppedEvents) WriteEvents(context.Context, []eventstore.ReceivedEvent) error { return nil }

// serve answers the public API on ln until ln fails or is closed. It has no
// graceful shutdown yet: that needs a supervised goroutine from
// internal/platform, which arrives with the first long-running worker.
func serve(ln net.Listener, opts server.Options, stderr io.Writer) int {
	srv := newHTTPServer(routes(server.New(opts), web.Handler()))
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
