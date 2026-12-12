// Package postgres is the PostgreSQL adapter of the metastore module: the
// connection pool, the migration runner, and the sqlc-generated queries
// (package sqlcgen). Only cmd/gumption and the metastore module import it
// (docs/adr/0002-module-ports-and-implementations.md).
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Open connects to PostgreSQL and checks the connection with a ping.
func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	if dsn == "" {
		return nil, errors.New("postgres: empty DSN")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: ping: %w", err)
	}
	return pool, nil
}

// OpenLazy returns a pool for dsn without connecting: the first query
// connects. A server uses it so that it starts, and answers its probes,
// while PostgreSQL is still coming up; queries fail until it is reachable.
func OpenLazy(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	if dsn == "" {
		return nil, errors.New("postgres: empty DSN")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	return pool, nil
}
