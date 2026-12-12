//go:build integration

package postgres

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/snopoke/gumption/internal/metastore/postgres/sqlcgen"
)

// The repository's migrations (cmd/gumption embeds the same files through
// package schema, which this module may not import).
func repoMigrations() fs.FS { return os.DirFS("../../../schema/postgres") }

func openTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return openPool(t, server.NewDatabase(t))
}

func openPool(t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()
	pool, err := Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// TestMigrateRoundTrip applies the repository's migrations to an empty
// database, checks the version table, and writes and reads a row, through
// pgx and through the sqlc-generated queries.
func TestMigrateRoundTrip(t *testing.T) {
	ctx := t.Context()
	pool := openTestDB(t)

	applied, err := Migrate(ctx, pool, repoMigrations())
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) == 0 || applied[0] != (Applied{Version: 1, Source: "00001_init.sql"}) {
		t.Fatalf("applied = %+v, want 00001_init.sql first", applied)
	}
	if v := maxVersion(t, pool); v != applied[len(applied)-1].Version {
		t.Errorf("goose_db_version max = %d, want %d", v, applied[len(applied)-1].Version)
	}

	again, err := Migrate(ctx, pool, repoMigrations())
	if err != nil || len(again) != 0 {
		t.Fatalf("second run: applied %+v, err %v; want nothing to apply", again, err)
	}

	// The database is this test's own, so a plain table is fine.
	if _, err = pool.Exec(ctx, "CREATE TABLE roundtrip (id int PRIMARY KEY, name text)"); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "INSERT INTO roundtrip VALUES ($1, $2)", 7, "gumption"); err != nil {
		t.Fatal(err)
	}
	var name string
	if err = pool.QueryRow(ctx, "SELECT name FROM roundtrip WHERE id = $1", 7).Scan(&name); err != nil || name != "gumption" {
		t.Fatalf("read back %q, %v; want gumption", name, err)
	}

	num, err := sqlcgen.New(pool).ServerVersionNum(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if num < 180000 {
		t.Errorf("server_version_num = %d, want PostgreSQL 18 or later (migrations use uuidv7())", num)
	}
}

func maxVersion(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	var v int64
	if err := pool.QueryRow(t.Context(), "SELECT max(version_id) FROM goose_db_version WHERE is_applied").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// gateKey is an advisory lock the tests hold to stop a migration halfway.
const gateKey = 4242

// gatedMigrations has one migration that is not idempotent (CREATE TABLE
// fails the second time) and that, inside its transaction, waits for the
// test to release gateKey.
var gatedMigrations = fstest.MapFS{
	"00001_gated.sql": {Data: []byte("-- +goose Up\nCREATE TABLE once (id int);\nSELECT pg_advisory_xact_lock_shared(4242);\n")},
}

// TestMigrateConcurrentMigrators runs two migrators on one database, the
// second starting while the first is inside its migration: with the
// advisory lock, the second waits, then finds the migration applied. Both
// succeed and the migration is applied once.
func TestMigrateConcurrentMigrators(t *testing.T) {
	pool := openTestDB(t)
	results := overlap(t, pool, func(ctx context.Context, pool *pgxpool.Pool) (int, error) {
		applied, err := Migrate(ctx, pool, gatedMigrations)
		return len(applied), err
	})
	for i, r := range results {
		if r.err != nil {
			t.Errorf("migrator %d: %v", i, r.err)
		}
	}
	if results[0].applied != 1 || results[1].applied != 0 {
		t.Errorf("applied: first %d, second %d; want 1 and 0", results[0].applied, results[1].applied)
	}
	var rows int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM goose_db_version WHERE version_id = 1").Scan(&rows); err != nil || rows != 1 {
		t.Errorf("goose_db_version rows for version 1 = %d (%v), want 1", rows, err)
	}
}

// TestConcurrentMigratorsWithoutLockConflict is the control for the test
// above: the same two overlapping migrators without the lock (goose alone)
// both try the migration and the second fails, so the concurrent test can
// only pass because of the lock.
func TestConcurrentMigratorsWithoutLockConflict(t *testing.T) {
	pool := openTestDB(t)
	results := overlap(t, pool, func(ctx context.Context, pool *pgxpool.Pool) (int, error) {
		applied, err := up(ctx, pool, gatedMigrations)
		return len(applied), err
	})
	if results[0].err != nil || results[1].err == nil {
		t.Fatalf("results %+v; want the first to succeed and the second to collide with it", results)
	}
}

type result struct {
	applied int
	err     error
}

// overlap runs f twice so that the runs overlap: the first is stopped inside
// gatedMigrations by the gate, the second starts and is seen waiting on a
// lock, then the gate opens. Each run gets its own pool on pool's database,
// as two processes would. It returns both results, first run first.
func overlap(t *testing.T, pool *pgxpool.Pool, f func(context.Context, *pgxpool.Pool) (int, error)) [2]result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	gate, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Release()
	if _, err := gate.Exec(ctx, "SELECT pg_advisory_lock($1)", gateKey); err != nil {
		t.Fatal(err)
	}
	var results [2]result
	done := make(chan struct{}, 2)
	for i := range 2 {
		own := openPool(t, pool.Config().ConnString())
		go func() {
			defer func() { done <- struct{}{} }()
			results[i].applied, results[i].err = f(ctx, own)
		}()
		// The first waits at the gate; the second at the migration lock,
		// or, without it, behind the first's uncommitted CREATE TABLE.
		waitFor(t, func() bool { return lockWaiters(t, pool) == i+1 })
	}
	if _, err := gate.Exec(ctx, "SELECT pg_advisory_unlock($1)", gateKey); err != nil {
		t.Fatal(err)
	}
	<-done
	<-done
	return results
}

// lockWaiters counts the sessions of this test's database that wait on a
// lock.
func lockWaiters(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
  WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestMigrateWaitsForLock holds the migration lock from another session and
// checks that Migrate waits for it before it touches the schema, then
// finishes once the lock is released.
func TestMigrateWaitsForLock(t *testing.T) {
	ctx := t.Context()
	pool := openTestDB(t)
	holder, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_lock($1)", MigrationLockKey); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := Migrate(ctx, pool, repoMigrations())
		done <- err
	}()
	waitFor(t, func() bool { return waitingForLock(ctx, t, pool) })
	select {
	case err := <-done:
		t.Fatalf("Migrate returned while another session held the lock: %v", err)
	default:
	}
	if tableExists(ctx, t, pool, "goose_db_version") {
		t.Fatal("goose_db_version was created before the lock was granted")
	}

	if _, err := holder.Exec(ctx, "SELECT pg_advisory_unlock($1)", MigrationLockKey); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Migrate did not finish after the lock was released")
	}
	if !tableExists(ctx, t, pool, "goose_db_version") {
		t.Error("goose_db_version missing after Migrate")
	}
}

// TestMigrateCancelWhileWaiting: a migrator whose context ends while it
// waits for the lock gives up with the context's error.
func TestMigrateCancelWhileWaiting(t *testing.T) {
	pool := openTestDB(t)
	unlock, err := lockMigrations(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := unlock(); err != nil {
			t.Error(err)
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if _, err := Migrate(ctx, pool, repoMigrations()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

// TestMigrateStepsRunUnderLock: steps run after the PostgreSQL migrations
// while the lock is held; a step's error is returned and the lock is
// released, so the next migrator can run.
func TestMigrateStepsRunUnderLock(t *testing.T) {
	ctx := t.Context()
	pool := openTestDB(t)
	stepErr := errors.New("step failed")
	var held, ranAfter bool
	_, err := Migrate(ctx, pool, repoMigrations(), func(ctx context.Context) error {
		held = lockHeld(ctx, t, pool)
		ranAfter = tableExists(ctx, t, pool, "goose_db_version")
		return stepErr
	})
	if !errors.Is(err, stepErr) {
		t.Fatalf("err = %v, want the step's error", err)
	}
	if !held || !ranAfter {
		t.Errorf("step ran with lock held = %v, after the migrations = %v; want both", held, ranAfter)
	}
	if lockHeld(ctx, t, pool) {
		t.Error("lock still held after Migrate returned")
	}
	if _, err := Migrate(ctx, pool, repoMigrations()); err != nil {
		t.Fatalf("next migrator: %v", err)
	}
}

// lockSQL matches the migration lock in pg_locks: a bigint advisory key is
// stored as classid (high 32 bits) and objid (low 32 bits), objsubid 1.
const lockSQL = `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND objsubid = 1
  AND database = (SELECT oid FROM pg_database WHERE datname = current_database())
  AND ((classid::bigint << 32) | objid::bigint) = $1 AND granted = $2`

func lockHeld(ctx context.Context, t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	return countLocks(ctx, t, pool, true) > 0
}

func waitingForLock(ctx context.Context, t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	return countLocks(ctx, t, pool, false) > 0
}

func countLocks(ctx context.Context, t *testing.T, pool *pgxpool.Pool, granted bool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx, lockSQL, MigrationLockKey, granted).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func tableExists(ctx context.Context, t *testing.T, pool *pgxpool.Pool, name string) bool {
	t.Helper()
	var ok bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", name).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
