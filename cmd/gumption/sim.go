package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/snopoke/gumption/cmd/gumption/sim"
)

// simFlags are the settings of one `gumption sim` invocation.
type simFlags struct {
	out, url, key, start, profile string
	rate                          float64
	duration                      time.Duration
	seed                          uint64
	seedSet, realtime, print      bool
}

const simIngestKeyEnv = "GUMPTION_INGEST_KEY"

// runSim generates synthetic task events (docs/sim.md). It returns the
// process exit code.
func runSim(args []string, stdout, stderr io.Writer) int {
	f, code := parseSimFlags(args, stderr)
	if code >= 0 {
		return code
	}
	if err := simulate(f, stdout, stderr); err != nil {
		logf(stderr, "gumption sim: %v\n", err)
		return 1
	}
	return 0
}

// parseSimFlags parses the flags; a code of 0 or more means exit with it.
func parseSimFlags(args []string, stderr io.Writer) (simFlags, int) {
	var f simFlags
	fs := flag.NewFlagSet("gumption sim", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&f.out, "out", "", "write NDJSON to `path` (\"-\" for stdout, the default without --url)")
	fs.StringVar(&f.url, "url", "", "POST batches to this ingest `URL`, e.g. http://localhost:8080/ingest/v1/events")
	fs.StringVar(&f.key, "key", "", "ingest `key` for --url (default $"+simIngestKeyEnv+")")
	fs.Float64Var(&f.rate, "rate", 10, "runs enqueued per second, on average")
	fs.DurationVar(&f.duration, "duration", time.Minute, "enqueue runs for this long (simulated time)")
	fs.Uint64Var(&f.seed, "seed", 0, "random seed; the same seed, --start, profile and flags give the same events (default: random, printed)")
	fs.StringVar(&f.start, "start", "", "RFC 3339 `time` of the window's start (default: now, minus --duration unless --realtime)")
	fs.BoolVar(&f.realtime, "realtime", false, "send each event at its timestamp instead of all at once")
	fs.StringVar(&f.profile, "profile", "", "workload profile `file` (JSON; default: the built-in profile)")
	fs.BoolVar(&f.print, "print-profile", false, "print the workload profile as JSON and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return f, 0
		}
		return f, 2
	}
	if fs.NArg() > 0 {
		logf(stderr, "gumption sim: unexpected argument %q\n", fs.Arg(0))
		return f, 2
	}
	keySet := false
	fs.Visit(func(fl *flag.Flag) {
		f.seedSet = f.seedSet || fl.Name == "seed"
		keySet = keySet || fl.Name == "key"
	})
	if !keySet {
		// Read after parsing, so help and usage never print the key.
		f.key = os.Getenv(simIngestKeyEnv)
	}
	if f.out != "" && f.url != "" {
		logf(stderr, "gumption sim: --out and --url are exclusive\n")
		return f, 2
	}
	return f, -1
}

// simulate generates the events and sends them where the flags say.
func simulate(f simFlags, stdout, stderr io.Writer) error {
	profile, err := loadSimProfile(f.profile)
	if err != nil {
		return err
	}
	if f.print {
		return printProfile(profile, stdout)
	}
	opts, err := simOptions(f, time.Now())
	if err != nil {
		return err
	}
	gen, err := sim.New(profile, opts)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// After the first signal, restore the default handling, so a second
	// Ctrl-C kills the process during the final flush.
	context.AfterFunc(ctx, stop)
	sink, closeSink, err := openSimSink(f, stdout)
	if err != nil {
		return err
	}
	var pacing *sim.Pacing
	if f.realtime {
		pacing = &sim.Pacing{Now: time.Now, Sleep: sleepCtx}
	}
	n, err := sim.Stream(ctx, gen, sink, pacing)
	err = errors.Join(err, closeSink())
	logf(stderr, "gumption sim: %d events, seed %d, start %s\n", n, opts.Seed, opts.Start.UTC().Format(time.RFC3339Nano))
	if hs, ok := sink.(*sim.HTTPSink); ok {
		logf(stderr, "gumption sim: ingest accepted %d, rejected %d\n", hs.Accepted, hs.Rejected)
	}
	return err
}

func loadSimProfile(path string) (sim.Profile, error) {
	if path == "" {
		return sim.DefaultProfile(), nil
	}
	data, err := os.ReadFile(path) //nolint:gosec // the operator names the profile file on the command line
	if err != nil {
		return sim.Profile{}, err
	}
	return sim.LoadProfile(data)
}

func printProfile(p sim.Profile, stdout io.Writer) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "%s\n", data)
	return err
}

// simOptions turns the flags into generator options; now is the wall clock.
func simOptions(f simFlags, now time.Time) (sim.Options, error) {
	opts := sim.Options{Duration: f.duration, Rate: f.rate, Seed: f.seed}
	if f.duration > 100*365*24*time.Hour {
		return opts, errors.New("--duration must be at most 100 years")
	}
	if !f.seedSet {
		opts.Seed = uint64(now.UnixNano())
	}
	switch {
	case f.start != "":
		t, err := time.Parse(time.RFC3339Nano, f.start)
		if err != nil {
			return opts, fmt.Errorf("--start: %w", err)
		}
		opts.Start = t
	case f.realtime:
		opts.Start = now
	default:
		opts.Start = now.Add(-f.duration)
	}
	// Event IDs are UUIDv7 and the protocol's timestamps are four-digit
	// years from 1970; leave room for the window and the runs' tails.
	if opts.Start.Year() < 1971 || opts.Start.Year() > 9000 {
		if f.start == "" {
			return opts, errors.New("--duration reaches back before 1971; set --start or a shorter --duration")
		}
		return opts, errors.New("--start must be between 1971 and 9000")
	}
	return opts, nil
}

// openSimSink returns the sink the flags name and a function that closes it.
func openSimSink(f simFlags, stdout io.Writer) (sim.Sink, func() error, error) {
	noop := func() error { return nil }
	switch {
	case f.url != "":
		u, err := url.Parse(f.url)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, nil, fmt.Errorf("--url must be an http or https URL, got %q", f.url)
		}
		return &sim.HTTPSink{URL: f.url, Key: f.key, Client: &http.Client{Timeout: 30 * time.Second}}, noop, nil
	case f.out == "" || f.out == "-":
		return sim.NewWriterSink(stdout), noop, nil
	default:
		file, err := os.Create(f.out)
		if err != nil {
			return nil, nil, err
		}
		return sim.NewWriterSink(file), file.Close, nil
	}
}

// sleepCtx waits for d or until ctx is done.
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
