package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/snopoke/gumption/internal/eventstore/clickhouse"
	"github.com/snopoke/gumption/internal/metastore/postgres"
	"github.com/snopoke/gumption/schema"
)

// Environment variables that set the database DSNs when the flags do not.
// A configuration file replaces them in m1-001.
const (
	envPostgresDSN   = "GUMPTION_POSTGRES_DSN"
	envClickHouseDSN = "GUMPTION_CLICKHOUSE_DSN"
)

// runMigrate parses the migrate flags and applies the migrations embedded
// from schema/ to PostgreSQL, then ClickHouse, behind the PostgreSQL
// migration advisory lock. It returns the process exit code.
func runMigrate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gumption migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	// The defaults are resolved after parsing, so -h never prints a DSN (and
	// its password) taken from the environment.
	pgDSN := fs.String("postgres", "",
		"PostgreSQL `DSN` (default $"+envPostgresDSN+", else the compose.yaml database)")
	chDSN := fs.String("clickhouse", "",
		"ClickHouse `DSN` (default $"+envClickHouseDSN+", else the compose.yaml database)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		logf(stderr, "gumption migrate: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pg := firstSet(*pgDSN, os.Getenv(envPostgresDSN), postgres.DefaultDSN)
	ch := firstSet(*chDSN, os.Getenv(envClickHouseDSN), clickhouse.DefaultDSN)
	if err := migrate(ctx, pg, ch, stdout); err != nil {
		logf(stderr, "gumption migrate: %v\n", err)
		return 1
	}
	return 0
}

// migrate connects to both stores and applies their pending migrations,
// writing one line per applied migration to out.
func migrate(ctx context.Context, pgDSN, chDSN string, out io.Writer) (err error) {
	pool, err := postgres.Open(ctx, pgDSN)
	if err != nil {
		return err
	}
	defer pool.Close()
	ch, err := clickhouse.Open(ctx, chDSN)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, ch.Close()) }()

	var chApplied []clickhouse.Applied
	pgApplied, err := postgres.Migrate(ctx, pool, schema.Postgres(), func(ctx context.Context) error {
		var chErr error
		chApplied, chErr = clickhouse.Migrate(ctx, ch, schema.ClickHouse())
		return chErr
	})
	for _, a := range pgApplied {
		logf(out, "postgres: applied %s\n", a.Source)
	}
	for _, a := range chApplied {
		logf(out, "clickhouse: applied %s\n", a.Source)
	}
	if err != nil {
		return err
	}
	logf(out, "migrations: up to date (postgres %d applied, clickhouse %d applied)\n", len(pgApplied), len(chApplied))
	return nil
}

// firstSet returns the first non-empty value.
func firstSet(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
