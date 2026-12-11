// Command gumption is the Gumption server and operator CLI.
//
// Subcommands are added by later features; see
// feature_list.json. This file keeps main tiny so the logic stays testable in
// run.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

// version is the release version, stamped at build time with
// -ldflags "-X main.version=v1.2.3". Unstamped builds report "dev".
var version = "dev"

const usage = `gumption: observability for background task queues

Usage:
  gumption <command>

Commands:
  serve     serve the API and web UI (flags: --config PATH, --listen ADDR)
  sim       generate synthetic task events (gumption sim -h; docs/sim.md)
  migrate   apply the PostgreSQL and ClickHouse migrations
            (flags: --config PATH, --postgres DSN, --clickhouse DSN)
  config    validate: check the configuration and print it, secrets redacted
  version   print the version and exit
  help      show this help

Configuration: one YAML file (--config PATH or $GUMPTION_CONFIG), every key
overridable by a GUMPTION_* environment variable; see docs/configuration.md.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes one CLI invocation and returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "serve":
			return runServe(args[1:], stderr)
		case "migrate":
			return runMigrate(args[1:], stdout, stderr)
		case "sim":
			return runSim(args[1:], stdout, stderr)
		case "config":
			return runConfig(args[1:], stdout, stderr)
		}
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
