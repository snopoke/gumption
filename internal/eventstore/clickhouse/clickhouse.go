// Package clickhouse is the ClickHouse adapter of the eventstore module:
// the connection and the migration runner. Only cmd/gumption and the
// eventstore module import it
// (docs/adr/0002-module-ports-and-implementations.md).
package clickhouse

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	// Registers the "clickhouse" database/sql driver.
	_ "github.com/ClickHouse/clickhouse-go/v2"
)

// Open connects to ClickHouse and checks the connection with a ping.
func Open(ctx context.Context, dsn string) (*sql.DB, error) {
	if dsn == "" {
		return nil, errors.New("clickhouse: empty DSN")
	}
	db, err := sql.Open("clickhouse", dsn)
	if err != nil {
		return nil, fmt.Errorf("clickhouse: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("clickhouse: ping: %w", err), db.Close())
	}
	return db, nil
}
