package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/snopoke/gumption/internal/api/httpapi"
)

const (
	// defaultAddr is where `gumption serve` listens without --addr. The
	// configuration file (m1-001) will take over this setting.
	defaultAddr       = ":8080"
	readHeaderTimeout = 10 * time.Second
	shutdownTimeout   = 30 * time.Second
)

// serve runs the HTTP server until ctx is cancelled, then shuts it down
// gracefully. It prints "listening on <addr>" to stdout once the port is
// open and logs JSON to stderr.
func serve(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gumption serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", defaultAddr, "listen address, host:port (port 0 picks a free port)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		writeLine(stderr, fmt.Sprintf("gumption serve: unexpected argument %q", fs.Arg(0)))
		return 2
	}
	logger := slog.New(slog.NewJSONHandler(stderr, nil))
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", *addr)
	if err != nil {
		logger.ErrorContext(ctx, "cannot listen", "addr", *addr, "error", err)
		return 1
	}
	srv := &http.Server{
		Handler:           httpapi.New(httpapi.Options{Logger: logger}),
		ReadHeaderTimeout: readHeaderTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
	shutdownDone := make(chan struct{})
	stopWatching := context.AfterFunc(ctx, func() {
		defer close(shutdownDone)
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil {
			logger.ErrorContext(sctx, "shutdown incomplete", "error", err)
		}
	})
	defer stopWatching()
	writeLine(stdout, "listening on "+ln.Addr().String())
	logger.InfoContext(ctx, "listening", "addr", ln.Addr().String())
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		logger.ErrorContext(ctx, "server stopped", "error", err)
		return 1
	}
	<-shutdownDone
	logger.InfoContext(ctx, "stopped")
	return 0
}

// writeLine writes s and a newline; a failed write has nowhere to go.
func writeLine(w io.Writer, s string) {
	if _, err := io.WriteString(w, s+"\n"); err != nil {
		return
	}
}
