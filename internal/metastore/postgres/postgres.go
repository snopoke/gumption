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

// DefaultDSN is the database of the development compose file (compose.yaml).
const DefaultDSN = "postgres://gumption:gumption@127.0.0.1:5432/gumption?sslmode=disable" //nolint:gosec // G101: the development-only credentials of compose.yaml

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
