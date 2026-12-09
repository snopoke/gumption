package schema_test

import (
	"io/fs"
	"regexp"
	"testing"

	"github.com/snopoke/gumption/schema"
)

// Migration files are goose SQL files with a 5-digit version.
var migrationName = regexp.MustCompile(`^[0-9]{5}_[a-z0-9_]+\.sql$`)

func TestMigrationsAreEmbedded(t *testing.T) {
	for name, fsys := range map[string]fs.FS{"postgres": schema.Postgres(), "clickhouse": schema.ClickHouse()} {
		t.Run(name, func(t *testing.T) {
			entries, err := fs.ReadDir(fsys, ".")
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) == 0 {
				t.Fatal("no migrations embedded")
			}
			for _, e := range entries {
				if !migrationName.MatchString(e.Name()) {
					t.Errorf("%s: want NNNNN_description.sql", e.Name())
				}
			}
			if _, err := fs.Stat(fsys, "00001_init.sql"); err != nil {
				t.Errorf("first migration: %v", err)
			}
		})
	}
}
