package postgres

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// MigrationLockKey is the PostgreSQL advisory lock key that serialises
// migrations: every migrator takes it before it reads or changes the schema,
// so concurrent `gumption migrate` runs (or replicas starting together)
// apply each migration once. The value is the first 8 bytes of
// sha256("gumption:migrate"); other advisory locks (worker leadership) use
// other keys.
const MigrationLockKey int64 = 0x3ab5c68d74d03132

// Applied is one migration that a run applied.
type Applied struct {
	Version int64
	Source  string // file name, e.g. 00001_init.sql
}

// Step is more migration work to run while the lock is held, after the
// PostgreSQL migrations: `gumption migrate` passes the ClickHouse migrations,
// so one lock serialises both stores.
type Step func(ctx context.Context) error

// Migrate applies every pending migration in fsys (goose SQL files at its
// root) to the database behind pool, then runs each step, all while holding
// the advisory lock MigrationLockKey. A second migrator blocks until the
// first is done and then finds nothing to apply. Migrations are
// forward-only: Migrate never runs a Down section.
func Migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, steps ...Step) (applied []Applied, err error) {
	if pool.Config().MaxConns < 2 {
		// The lock holds one connection and goose needs another.
		return nil, errors.New("postgres: migrate needs a pool of at least 2 connections")
	}
	unlock, err := lockMigrations(ctx, pool)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, unlock()) }()

	applied, err = up(ctx, pool, fsys)
	if err != nil {
		return applied, err
	}
	for _, step := range steps {
		if err := step(ctx); err != nil {
			return applied, err
		}
	}
	return applied, nil
}

// up runs goose on fsys. The caller holds the migration lock.
func up(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) (applied []Applied, err error) {
	db := stdlib.OpenDBFromPool(pool)
	// Closes the database/sql wrapper only, not pool.
	defer func() { err = errors.Join(err, db.Close()) }()
	p, err := goose.NewProvider(goose.DialectPostgres, db, fsys, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return nil, fmt.Errorf("postgres: migrations: %w", err)
	}
	results, err := p.Up(ctx)
	applied = make([]Applied, 0, len(results))
	for _, r := range results {
		if r.Error == nil {
			applied = append(applied, Applied{Version: r.Source.Version, Source: path.Base(r.Source.Path)})
		}
	}
	if err != nil {
		return applied, fmt.Errorf("postgres: migrate: %w", err)
	}
	return applied, nil
}

// lockMigrations takes the session-level advisory lock on a connection of
// its own, waiting for any other holder, and returns the function that
// releases it. The lock lives as long as that connection's session, so a
// migrator that dies frees it.
func lockMigrations(ctx context.Context, pool *pgxpool.Pool) (unlock func() error, err error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("postgres: migration lock: %w", err)
	}
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", MigrationLockKey); err != nil {
		conn.Release()
		return nil, fmt.Errorf("postgres: migration lock: %w", err)
	}
	return func() error {
		defer conn.Release()
		// Unlock even if the migration's context was cancelled.
		_, err := conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", MigrationLockKey)
		if err != nil {
			// The session may still hold the lock: close it rather than
			// return it to the pool.
			return errors.Join(fmt.Errorf("postgres: migration unlock: %w", err),
				conn.Conn().Close(context.WithoutCancel(ctx)))
		}
		return nil
	}, nil
}
