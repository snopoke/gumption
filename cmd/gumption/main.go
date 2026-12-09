// Command gumption is the Gumption server and operator CLI.
//
// Subcommands are added by later features (serve, sim, config, ...); see
// feature_list.json. This file keeps main tiny so the logic stays testable in
// run.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
)

// version is the release version, stamped at build time with
// -ldflags "-X main.version=v1.2.3". Unstamped builds report "dev".
var version = "dev"

const usage = `gumption: observability for background task queues

Usage:
  gumption <command>

Commands:
  serve     run the server (gumption serve -h for flags)
  version   print the version and exit
  help      show this help
`

func main() {
	// SIGINT or SIGTERM cancels ctx; long-running commands then shut down
	// gracefully.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run executes one CLI invocation and returns the process exit code.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "serve" {
		return serve(ctx, args[1:], stdout, stderr)
	}
	out, text, code := dispatch(args, stdout, stderr)
	if _, err := io.WriteString(out, text); err != nil {
		// Nowhere left to report it: the output stream itself failed.
		return 1
	}
	return code
}

// dispatch picks the command: what to print, to which stream, and the exit
// code to return once it is printed.
func dispatch(args []string, stdout, stderr io.Writer) (out io.Writer, text string, code int) {
	if len(args) == 0 {
		return stderr, usage, 2
	}
	switch args[0] {
	case "version", "--version", "-v":
		return stdout, versionString() + "\n", 0
	case "help", "--help", "-h":
		return stdout, usage, 0
	default:
		return stderr, fmt.Sprintf("gumption: unknown command %q\n\n%s", args[0], usage), 2
	}
}

// versionString returns "gumption <version>", adding the VCS revision when
// the binary was built from a git checkout.
func versionString() string {
	s := "gumption " + version
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return s
	}
	var rev, dirty string
	for _, kv := range info.Settings {
		switch kv.Key {
		case "vcs.revision":
			rev = kv.Value
		case "vcs.modified":
			if kv.Value == "true" {
				dirty = "-dirty"
			}
		}
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	if rev != "" {
		s += " (" + rev + dirty + ")"
	}
	return s
}
