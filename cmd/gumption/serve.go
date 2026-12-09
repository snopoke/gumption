package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/snopoke/gumption/internal/api/server"
)

// defaultListen is where `gumption serve` listens unless --listen says
// otherwise. A configuration file replaces the flag in m1-001.
const defaultListen = ":8080"

// runServe parses the serve flags, listens, and serves until the listener
// fails. It returns the process exit code.
func runServe(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("gumption serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", defaultListen, "`address` (host:port) to serve the API on")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		logf(stderr, "gumption serve: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", *listen)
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
	srv := newHTTPServer(server.New(server.Options{}))
	logf(stderr, "gumption: serving the API on http://%s\n", ln.Addr())
	err := srv.Serve(ln)
	logf(stderr, "gumption serve: %v\n", err)
	return 1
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
