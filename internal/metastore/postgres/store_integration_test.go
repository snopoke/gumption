//go:build integration

package postgres

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/snopoke/gumption/internal/metastore"
	"github.com/snopoke/gumption/internal/metastore/postgres/sqlcgen"
)

// fakeClock is a settable clock, so the overlap window is tested without
// waiting.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// newStore migrates a fresh database and returns a Store on it, with a clock
// the test controls.
func newStore(t *testing.T) (*Store, *fakeClock) {
	t.Helper()
	pool := openTestDB(t)
	if _, err := Migrate(t.Context(), pool, repoMigrations()); err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{t: time.Date(2026, 12, 11, 12, 0, 0, 123456789, time.UTC)}
	return NewStore(pool, WithClock(clock.now)), clock
}

func mustProject(t *testing.T, s *Store, slug string) metastore.Project {
	t.Helper()
	p, err := s.CreateProject(t.Context(), slug, "Project "+slug)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func mustKey(t *testing.T, s *Store, projectID uuid.UUID, name string) metastore.NewIngestKey {
	t.Helper()
	k, err := s.CreateIngestKey(t.Context(), projectID, name)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func wantErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: err = %v, want %v", what, err, want)
	}
}

// authenticates reports whether secret authenticates now, and as which key.
func authenticates(t *testing.T, s *Store, secret string) (uuid.UUID, bool) {
	t.Helper()
	k, err := s.AuthenticateIngestKey(t.Context(), secret)
	if errors.Is(err, metastore.ErrNotFound) {
		return uuid.Nil, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return k.ID, true
}

func TestProjects(t *testing.T) {
	ctx := t.Context()
	s, clock := newStore(t)

	p := mustProject(t, s, "ocs-prod")
	if p.ID.Version() != 7 {
		t.Errorf("project ID %s is UUID version %d, want 7", p.ID, p.ID.Version())
	}
	if want := clock.now().Truncate(time.Microsecond); !p.CreatedAt.Equal(want) {
		t.Errorf("CreatedAt = %s, want %s", p.CreatedAt, want)
	}
	byID, err := s.ProjectByID(ctx, p.ID)
	if err != nil || byID != p {
		t.Fatalf("ProjectByID = %+v, %v; want %+v", byID, err, p)
	}
	bySlug, err := s.ProjectBySlug(ctx, "ocs-prod")
	if err != nil || bySlug != p {
		t.Fatalf("ProjectBySlug = %+v, %v; want %+v", bySlug, err, p)
	}

	_, err = s.CreateProject(ctx, "ocs-prod", "Again")
	wantErr(t, "duplicate slug", err, metastore.ErrConflict)
	_, err = s.CreateProject(ctx, "Bad Slug", "x")
	wantErr(t, "bad slug", err, metastore.ErrInvalid)
	_, err = s.CreateProject(ctx, "ok", "")
	wantErr(t, "empty name", err, metastore.ErrInvalid)
	_, err = s.CreateProject(ctx, "ok", "a\x00b")
	wantErr(t, "NUL in name", err, metastore.ErrInvalid)
	_, err = s.ProjectByID(ctx, uuid.Must(uuid.NewV7()))
	wantErr(t, "unknown ID", err, metastore.ErrNotFound)
	_, err = s.ProjectBySlug(ctx, "nope")
	wantErr(t, "unknown slug", err, metastore.ErrNotFound)
}

// TestProjectConstraintsInSchema checks the migration enforces the slug and
// name rules itself, for writers that skip the Go validation.
func TestProjectConstraintsInSchema(t *testing.T) {
	s, _ := newStore(t)
	for _, slug := range []string{"Bad", "-a", "0190a6d2-7b3c-7def-8123-456789abcdef", "0190a6d27b3c7def8123456789abcdef"} {
		_, err := s.q.CreateProject(t.Context(), createProjectParams(slug, "name"))
		wantErr(t, "schema slug "+slug, mapError(err, slug), metastore.ErrInvalid)
	}
	_, err := s.q.CreateProject(t.Context(), createProjectParams("ok", ""))
	wantErr(t, "schema empty name", mapError(err, "ok"), metastore.ErrInvalid)
	// PostgreSQL rejects NUL in text (SQLSTATE 22021); mapError keeps it ErrInvalid.
	_, err = s.q.CreateProject(t.Context(), createProjectParams("ok", "a\x00b"))
	wantErr(t, "schema NUL in name", mapError(err, "ok"), metastore.ErrInvalid)
}

func TestIngestKeyCreateAndAuthenticate(t *testing.T) {
	ctx := t.Context()
	s, _ := newStore(t)
	p := mustProject(t, s, "p1")
	other := mustProject(t, s, "p2")

	k := mustKey(t, s, p.ID, "celery workers")
	if k.ProjectID != p.ID || k.Name != "celery workers" || k.ExpiresAt != nil || k.RevokedAt != nil {
		t.Fatalf("new key = %+v", k.IngestKey)
	}
	if k.Hint != k.Secret[:metastore.IngestKeyHintLen] {
		t.Errorf("Hint = %q, want the secret's first %d characters", k.Hint, metastore.IngestKeyHintLen)
	}
	mustKey(t, s, other.ID, "")

	got, err := s.AuthenticateIngestKey(ctx, k.Secret)
	if err != nil || got != k.IngestKey {
		t.Fatalf("AuthenticateIngestKey = %+v, %v; want %+v", got, err, k.IngestKey)
	}
	for _, bad := range []string{"", "nope", k.Hint, k.Secret[:len(k.Secret)-1] + "x"} {
		_, err = s.AuthenticateIngestKey(ctx, bad)
		wantErr(t, "authenticate "+bad, err, metastore.ErrNotFound)
	}

	_, err = s.CreateIngestKey(ctx, uuid.Must(uuid.NewV7()), "")
	wantErr(t, "key for unknown project", err, metastore.ErrNotFound)
	_, err = s.CreateIngestKey(ctx, p.ID, string(bytes.Repeat([]byte("a"), metastore.MaxKeyNameLen+1)))
	wantErr(t, "long key name", err, metastore.ErrInvalid)
	_, err = s.CreateIngestKey(ctx, p.ID, "a\x00b")
	wantErr(t, "NUL in key name", err, metastore.ErrInvalid)

	keys, err := s.ListIngestKeys(ctx, p.ID)
	if err != nil || len(keys) != 1 || keys[0] != k.IngestKey {
		t.Fatalf("ListIngestKeys = %+v, %v; want just %+v", keys, err, k.IngestKey)
	}
}

// TestIngestKeyStoredHashed checks that no column of ingest_keys holds the
// secret, only its SHA-256 and the short hint.
func TestIngestKeyStoredHashed(t *testing.T) {
	ctx := t.Context()
	s, _ := newStore(t)
	k := mustKey(t, s, mustProject(t, s, "p").ID, "")

	var row string
	if err := s.pool.QueryRow(ctx, "SELECT row_to_json(k)::text FROM ingest_keys k").Scan(&row); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains([]byte(row), []byte(k.Secret)) || bytes.Contains([]byte(row), []byte(k.Secret[len(IngestKeyPrefix):])) {
		t.Fatalf("ingest_keys row holds the secret: %s", row)
	}
	var hash []byte
	if err := s.pool.QueryRow(ctx, "SELECT key_hash FROM ingest_keys WHERE id = $1", k.ID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(hash, hashSecret(k.Secret)) {
		t.Fatalf("key_hash = %x, want sha256 of the secret", hash)
	}
}

// TestIngestKeyRotationOverlap: during the overlap window both the old and
// the new key authenticate; at its end only the new one does.
func TestIngestKeyRotationOverlap(t *testing.T) {
	ctx := t.Context()
	s, clock := newStore(t)
	p := mustProject(t, s, "p")
	old := mustKey(t, s, p.ID, "prod")

	clock.advance(time.Minute)
	rotatedAt := clock.now().Truncate(time.Microsecond)
	fresh, err := s.RotateIngestKey(ctx, p.ID, old.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.ID == old.ID || fresh.Secret == old.Secret || fresh.ProjectID != p.ID || fresh.Name != "prod" {
		t.Fatalf("rotated key = %+v; want a new key of project %s named prod", fresh.IngestKey, p.ID)
	}

	for _, step := range []struct {
		advance        time.Duration
		oldOK, freshOK bool
	}{
		{0, true, true},
		{time.Hour - time.Microsecond, true, true}, // last instant of the window
		{time.Microsecond, false, true},            // the window has ended
		{24 * time.Hour, false, true},
	} {
		clock.advance(step.advance)
		if id, ok := authenticates(t, s, old.Secret); ok != step.oldOK || (ok && id != old.ID) {
			t.Errorf("at %s: old key authenticates = %v, want %v", clock.now(), ok, step.oldOK)
		}
		if id, ok := authenticates(t, s, fresh.Secret); ok != step.freshOK || (ok && id != fresh.ID) {
			t.Errorf("at %s: new key authenticates = %v, want %v", clock.now(), ok, step.freshOK)
		}
	}

	keys, err := s.ListIngestKeys(ctx, p.ID)
	if err != nil || len(keys) != 2 || keys[0].ID != old.ID || keys[1].ID != fresh.ID {
		t.Fatalf("ListIngestKeys = %+v, %v; want old then new", keys, err)
	}
	if want := rotatedAt.Add(time.Hour); keys[0].ExpiresAt == nil || !keys[0].ExpiresAt.Equal(want) {
		t.Errorf("old key ExpiresAt = %v, want %s", keys[0].ExpiresAt, want)
	}

	_, err = s.RotateIngestKey(ctx, p.ID, old.ID, time.Hour)
	wantErr(t, "rotate an expired key", err, metastore.ErrConflict)
}

func TestIngestKeyRotationEdges(t *testing.T) {
	ctx := t.Context()
	s, clock := newStore(t)
	p := mustProject(t, s, "p")

	// Overlap 0: the old key stops at once.
	k := mustKey(t, s, p.ID, "")
	k2, err := s.RotateIngestKey(ctx, p.ID, k.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := authenticates(t, s, k.Secret); ok {
		t.Error("overlap 0: old key still authenticates")
	}

	// A key is rotated once: rotating it again inside its window (a repeated
	// request) is refused and leaves its expiry and the key list unchanged.
	k3, err := s.RotateIngestKey(ctx, p.ID, k2.ID, 2*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	firstEnd := clock.now().Truncate(time.Microsecond).Add(2 * time.Hour)
	clock.advance(time.Hour)
	_, err = s.RotateIngestKey(ctx, p.ID, k2.ID, 24*time.Hour)
	wantErr(t, "rotate a key in its overlap window", err, metastore.ErrConflict)
	keys, err := s.ListIngestKeys(ctx, p.ID)
	if err != nil || len(keys) != 3 {
		t.Fatalf("ListIngestKeys = %d keys, %v; want 3 (k, k2, k3)", len(keys), err)
	}
	if keys[1].ID != k2.ID || keys[1].ExpiresAt == nil || !keys[1].ExpiresAt.Equal(firstEnd) {
		t.Errorf("k2 = %+v, want ExpiresAt %s", keys[1], firstEnd)
	}
	if _, ok := authenticates(t, s, k2.Secret); !ok {
		t.Error("k2 should still authenticate inside its window")
	}
	if _, ok := authenticates(t, s, k3.Secret); !ok {
		t.Error("k3 should authenticate")
	}

	for _, d := range []time.Duration{-time.Second, metastore.MaxRotationOverlap + time.Second} {
		_, err = s.RotateIngestKey(ctx, p.ID, k3.ID, d)
		wantErr(t, "overlap "+d.String(), err, metastore.ErrInvalid)
	}
	_, err = s.RotateIngestKey(ctx, p.ID, uuid.Must(uuid.NewV7()), time.Hour)
	wantErr(t, "rotate an unknown key", err, metastore.ErrNotFound)
}

func TestIngestKeyRevoke(t *testing.T) {
	ctx := t.Context()
	s, clock := newStore(t)
	p := mustProject(t, s, "p")
	k := mustKey(t, s, p.ID, "")
	revokedAt := clock.now().Truncate(time.Microsecond)

	if err := s.RevokeIngestKey(ctx, p.ID, k.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := authenticates(t, s, k.Secret); ok {
		t.Fatal("revoked key still authenticates")
	}
	clock.advance(time.Hour)
	if err := s.RevokeIngestKey(ctx, p.ID, k.ID); err != nil {
		t.Fatalf("second revoke: %v", err)
	}
	keys, err := s.ListIngestKeys(ctx, p.ID)
	if err != nil || len(keys) != 1 || keys[0].RevokedAt == nil || !keys[0].RevokedAt.Equal(revokedAt) {
		t.Fatalf("ListIngestKeys = %+v, %v; want RevokedAt kept at %s", keys, err, revokedAt)
	}
	_, err = s.RotateIngestKey(ctx, p.ID, k.ID, time.Hour)
	wantErr(t, "rotate a revoked key", err, metastore.ErrConflict)
	wantErr(t, "revoke an unknown key", s.RevokeIngestKey(ctx, p.ID, uuid.Must(uuid.NewV7())), metastore.ErrNotFound)
}

// TestIngestKeyCrossProject: a key cannot be rotated or revoked through
// another project, so a handler that passes the path's project cannot reach
// another project's key by its ID.
func TestIngestKeyCrossProject(t *testing.T) {
	ctx := t.Context()
	s, _ := newStore(t)
	mine := mustProject(t, s, "mine")
	theirs := mustProject(t, s, "theirs")
	k := mustKey(t, s, theirs.ID, "")

	_, err := s.RotateIngestKey(ctx, mine.ID, k.ID, time.Hour)
	wantErr(t, "rotate another project's key", err, metastore.ErrNotFound)
	wantErr(t, "revoke another project's key", s.RevokeIngestKey(ctx, mine.ID, k.ID), metastore.ErrNotFound)
	keys, err := s.ListIngestKeys(ctx, theirs.ID)
	if err != nil || len(keys) != 1 || keys[0] != k.IngestKey {
		t.Fatalf("their keys = %+v, %v; want the key untouched", keys, err)
	}
	if _, ok := authenticates(t, s, k.Secret); !ok {
		t.Fatal("their key stopped authenticating")
	}
}

// TestRotationLocksTheKeyRow: rotation reads the old key with FOR UPDATE, so
// it waits for a transaction that holds the row and then sees that
// transaction's change. Here the other transaction revokes the key while the
// rotation waits; the rotation must then refuse (ErrConflict). Without the
// row lock, the rotation would read the key as active, block only at its own
// UPDATE, and succeed on a revoked key.
func TestRotationLocksTheKeyRow(t *testing.T) {
	ctx := t.Context()
	s, _ := newStore(t)
	k := mustKey(t, s, mustProject(t, s, "p").ID, "")

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// After the commit below this is a no-op (ErrTxClosed); on an early
		// failure it releases the row lock.
		if rbErr := tx.Rollback(context.WithoutCancel(ctx)); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
			t.Error(rbErr)
		}
	})
	if _, err = tx.Exec(ctx, "UPDATE ingest_keys SET revoked_at = now() WHERE id = $1", k.ID); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, rotErr := s.RotateIngestKey(context.WithoutCancel(ctx), k.ProjectID, k.ID, time.Hour)
		done <- rotErr
	}()
	waitForLockWait(t, s)
	select {
	case rotErr := <-done:
		t.Fatalf("rotation finished while the key row was locked: %v", rotErr)
	default:
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case rotErr := <-done:
		wantErr(t, "rotate a key revoked while the rotation waited", rotErr, metastore.ErrConflict)
	case <-time.After(30 * time.Second):
		t.Fatal("rotation still blocked after the locking transaction committed")
	}
	keys, err := s.ListIngestKeys(ctx, k.ProjectID)
	if err != nil || len(keys) != 1 {
		t.Fatalf("ListIngestKeys = %d keys, %v; want only the revoked key", len(keys), err)
	}
}

// waitForLockWait returns once some session of this test's database waits on
// a lock (the rotation waiting for the row), and fails after 30 seconds.
func waitForLockWait(t *testing.T, s *Store) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		err := s.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no session waited on a lock within 30s")
}

func TestStoreReportsDatabaseErrors(t *testing.T) {
	s, _ := newStore(t)
	s.pool.Close()
	ctx := t.Context()
	if _, err := s.CreateProject(ctx, "p", "p"); err == nil || errors.Is(err, metastore.ErrInvalid) {
		t.Errorf("CreateProject on a closed pool: %v", err)
	}
	if _, err := s.RotateIngestKey(ctx, uuid.Nil, uuid.Must(uuid.NewV7()), 0); err == nil {
		t.Error("RotateIngestKey on a closed pool: want an error")
	}
	if _, err := s.ListIngestKeys(ctx, uuid.Nil); err == nil {
		t.Error("ListIngestKeys on a closed pool: want an error")
	}
	if err := s.RevokeIngestKey(ctx, uuid.Nil, uuid.Nil); err == nil || errors.Is(err, metastore.ErrNotFound) {
		t.Errorf("RevokeIngestKey on a closed pool: %v", err)
	}
}

func createProjectParams(slug, name string) sqlcgen.CreateProjectParams {
	return sqlcgen.CreateProjectParams{Slug: slug, Name: name, CreatedAt: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)}
}
