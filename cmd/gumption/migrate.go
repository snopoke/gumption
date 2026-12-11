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

// runMigrate loads the configuration and applies the migrations embedded
// from schema/ to PostgreSQL (postgres.dsn), then ClickHouse
// (clickhouse.dsn), behind the PostgreSQL migration advisory lock. It
// returns the process exit code.
func runMigrate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gumption migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := configFlag(fs)
	// No flag default shows a DSN, so -h never prints a password.
	fs.String("postgres", "", "PostgreSQL `DSN` (overrides postgres.dsn)")
	fs.String("clickhouse", "", "ClickHouse `DSN` (overrides clickhouse.dsn)")
	if code, ok := parseFlags(fs, args, stderr); !ok {
		return code
	}
	cfg, err := loadConfig(*path, os.Environ(), flagSettings(fs, map[string]string{
		"postgres":   "postgres.dsn",
		"clickhouse": "clickhouse.dsn",
	}))
	if err != nil {
		logf(stderr, "gumption migrate: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := migrate(ctx, cfg.Config.Postgres.DSN, cfg.Config.ClickHouse.DSN, stdout); err != nil {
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
