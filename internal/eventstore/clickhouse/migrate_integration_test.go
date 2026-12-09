//go:build integration

package clickhouse_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"testing/fstest"

	"github.com/snopoke/gumption/internal/eventstore/clickhouse"
)

func open(t *testing.T) *sql.DB {
	t.Helper()
	db, err := clickhouse.Open(t.Context(), server.DSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

// execOnCleanup runs query when the test ends. t.Context is done by then,
// so it runs without a deadline.
func execOnCleanup(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	t.Cleanup(func() {
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Error(err)
		}
	})
}

// TestMigrateRoundTrip applies the repository's migrations, checks the
// version table and that a second run has nothing to do, then writes and
// reads a row.
func TestMigrateRoundTrip(t *testing.T) {
	ctx := t.Context()
	db := open(t)
	// cmd/gumption embeds the same files through package schema, which this
	// module may not import.
	migrations := os.DirFS("../../../schema/clickhouse")

	applied, err := clickhouse.Migrate(ctx, db, migrations)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) == 0 || applied[0] != (clickhouse.Applied{Version: 1, Source: "00001_init.sql"}) {
		t.Fatalf("applied = %+v, want 00001_init.sql first", applied)
	}
	var version int64
	if err = db.QueryRowContext(ctx, "SELECT max(version_id) FROM goose_db_version WHERE is_applied").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if want := applied[len(applied)-1].Version; version != want {
		t.Errorf("goose_db_version max = %d, want %d", version, want)
	}
	again, err := clickhouse.Migrate(ctx, db, migrations)
	if err != nil || len(again) != 0 {
		t.Fatalf("second run: applied %+v, err %v; want nothing to apply", again, err)
	}

	if _, err := db.ExecContext(ctx, "CREATE TABLE roundtrip (id UInt64, name String) ENGINE = MergeTree ORDER BY id"); err != nil {
		t.Fatal(err)
	}
	execOnCleanup(t, db, "DROP TABLE IF EXISTS roundtrip")
	if _, err := db.ExecContext(ctx, "INSERT INTO roundtrip VALUES (?, ?)", uint64(7), "gumption"); err != nil {
		t.Fatal(err)
	}
	var name string
	if err := db.QueryRowContext(ctx, "SELECT name FROM roundtrip WHERE id = ?", uint64(7)).Scan(&name); err != nil || name != "gumption" {
		t.Fatalf("read back %q, %v; want gumption", name, err)
	}
}

// TestMigrateAppliesNewMigrations: a migration added after the first run is
// applied by the next run, and DDL in it takes effect.
func TestMigrateAppliesNewMigrations(t *testing.T) {
	ctx := t.Context()
	db := open(t)
	if _, err := db.ExecContext(ctx, "CREATE DATABASE IF NOT EXISTS migrate_new"); err != nil {
		t.Fatal(err)
	}
	execOnCleanup(t, db, "DROP DATABASE IF EXISTS migrate_new")
	u, err := url.Parse(server.DSN)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/migrate_new"
	scoped, err := clickhouse.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := scoped.Close(); cerr != nil {
			t.Error(cerr)
		}
	})

	first := fstest.MapFS{"00001_init.sql": {Data: []byte("-- +goose Up\nSELECT 1;\n")}}
	if _, err = clickhouse.Migrate(ctx, scoped, first); err != nil {
		t.Fatal(err)
	}
	second := fstest.MapFS{
		"00001_init.sql":  first["00001_init.sql"],
		"00002_table.sql": {Data: []byte("-- +goose Up\nCREATE TABLE t2 (id UInt64) ENGINE = MergeTree ORDER BY id;\n")},
	}
	applied, err := clickhouse.Migrate(ctx, scoped, second)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || applied[0].Version != 2 {
		t.Fatalf("applied = %+v, want only version 2", applied)
	}
	var n uint64
	if err := scoped.QueryRowContext(ctx, "SELECT count() FROM system.tables WHERE database = 'migrate_new' AND name = 't2'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("table t2: count %d, %v; want 1", n, err)
	}
}

// TestServerUsesLowMemoryConfig: the server under test loaded
// deploy/clickhouse (the files compose.yaml mounts), so a setting the server
// rejects or ignores fails here.
func TestServerUsesLowMemoryConfig(t *testing.T) {
	ctx := t.Context()
	db := open(t)
	var ratio string
	if err := db.QueryRowContext(ctx,
		"SELECT value FROM system.server_settings WHERE name = 'max_server_memory_usage_to_ram_ratio'").Scan(&ratio); err != nil {
		t.Fatal(err)
	}
	if ratio != "0.5" {
		t.Errorf("max_server_memory_usage_to_ram_ratio = %s, want 0.5 (deploy/clickhouse/low-memory.xml)", ratio)
	}
	var logs uint64
	if err := db.QueryRowContext(ctx,
		"SELECT count() FROM system.tables WHERE database = 'system' AND name IN ('query_log', 'metric_log', 'trace_log')").Scan(&logs); err != nil {
		t.Fatal(err)
	}
	if logs != 0 {
		t.Errorf("%d system log tables exist; low-memory.xml turns them off", logs)
	}
	var threads string
	if err := db.QueryRowContext(ctx, "SELECT getSetting('max_threads')").Scan(&threads); err != nil {
		t.Fatal(err)
	}
	if threads != "2" {
		t.Errorf("max_threads = %s, want 2 (deploy/clickhouse/low-memory-users.xml)", threads)
	}
}
