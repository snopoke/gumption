//go:build integration

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/snopoke/gumption/internal/eventstore/clickhouse/chtest"
	"github.com/snopoke/gumption/internal/metastore/postgres/pgtest"
)

// TestMigrateCommand runs `gumption migrate` against real PostgreSQL and
// ClickHouse servers: the first run applies the embedded migrations of both
// stores, the second finds nothing to do.
func TestMigrateCommand(t *testing.T) {
	ctx := context.WithoutCancel(t.Context())
	pg, err := pgtest.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if stopErr := pg.Stop(); stopErr != nil {
			t.Error(stopErr)
		}
	})
	ch, err := chtest.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if stopErr := ch.Stop(); stopErr != nil {
			t.Error(stopErr)
		}
	})
	args := []string{"migrate", "--postgres", pg.NewDatabase(t), "--clickhouse", ch.DSN}

	var stdout, stderr bytes.Buffer
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("first run: exit %d, stderr %q", code, stderr.String())
	}
	for _, want := range []string{"postgres: applied 00001_init.sql", "clickhouse: applied 00001_init.sql"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("first run output %q lacks %q", stdout.String(), want)
		}
	}

	stdout.Reset()
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("second run: exit %d, stderr %q", code, stderr.String())
	}
	if want := "migrations: up to date (postgres 0 applied, clickhouse 0 applied)\n"; stdout.String() != want {
		t.Errorf("second run output = %q, want %q", stdout.String(), want)
	}
}
