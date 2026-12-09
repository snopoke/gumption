package clickhouse

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path"

	"github.com/pressly/goose/v3"
)

// Applied is one migration that a run applied.
type Applied struct {
	Version int64
	Source  string // file name, e.g. 00001_init.sql
}

// Migrate applies every pending migration in fsys (goose SQL files at its
// root) to the ClickHouse database behind db. Migrations are forward-only:
// Migrate never runs a Down section.
//
// ClickHouse has no lock that serialises migrators, so Migrate takes none:
// run it inside the PostgreSQL migration lock (internal/metastore/postgres,
// Migrate's steps), as `gumption migrate` does.
func Migrate(ctx context.Context, db *sql.DB, fsys fs.FS) ([]Applied, error) {
	p, err := goose.NewProvider(goose.DialectClickHouse, db, fsys, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return nil, fmt.Errorf("clickhouse: migrations: %w", err)
	}
	results, err := p.Up(ctx)
	applied := make([]Applied, 0, len(results))
	for _, r := range results {
		if r.Error == nil {
			applied = append(applied, Applied{Version: r.Source.Version, Source: path.Base(r.Source.Path)})
		}
	}
	if err != nil {
		return applied, fmt.Errorf("clickhouse: migrate: %w", err)
	}
	return applied, nil
}
