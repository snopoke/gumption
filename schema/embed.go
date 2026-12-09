// Package schema embeds the SQL migrations, so the binary carries them.
//
// schema/postgres holds the PostgreSQL migrations (internal/metastore) and
// schema/clickhouse the ClickHouse ones (internal/eventstore), as goose SQL
// files named NNNNN_description.sql. cmd/gumption is the only importer: it
// hands each module its fs.FS, so no module imports this package.
//
// This directory is human-owned (.github/CODEOWNERS).
package schema

import (
	"embed"
	"io/fs"
)

//go:embed postgres/*.sql clickhouse/*.sql
var migrations embed.FS

// Postgres returns the PostgreSQL migrations, with the files at its root.
func Postgres() fs.FS { return sub("postgres") }

// ClickHouse returns the ClickHouse migrations, with the files at its root.
func ClickHouse() fs.FS { return sub("clickhouse") }

func sub(dir string) fs.FS {
	f, err := fs.Sub(migrations, dir)
	if err != nil {
		// fs.Sub fails only on an invalid path; dir is a constant above.
		panic("schema: " + err.Error())
	}
	return f
}
