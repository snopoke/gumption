//go:build integration

package postgres

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/snopoke/gumption/internal/metastore"
	"github.com/snopoke/gumption/internal/metastore/postgres/sqlcgen"
)

const testHash = "$argon2id$v=19$m=64,t=1,p=1$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2U"

func tokenHash(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

func mustFirstUser(t *testing.T, s *Store) metastore.User {
	t.Helper()
	u, err := s.CreateFirstUser(t.Context(), "ada@example.com", "Ada", testHash)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestFirstUser(t *testing.T) {
	s, clock := newStore(t)
	ctx := t.Context()
	if anyUser, err := s.AnyUser(ctx); err != nil || anyUser {
		t.Fatalf("AnyUser on an empty install = %v, %v", anyUser, err)
	}
	u := mustFirstUser(t, s)
	if !u.InstanceAdmin || u.Email != "ada@example.com" || u.Name != "Ada" || u.PasswordHash != testHash ||
		!u.CreatedAt.Equal(clock.now().Truncate(time.Microsecond)) || u.ID.Version() != 7 {
		t.Errorf("user = %+v", u)
	}
	if anyUser, err := s.AnyUser(ctx); err != nil || !anyUser {
		t.Errorf("AnyUser after sign-up = %v, %v", anyUser, err)
	}
	_, err := s.CreateFirstUser(ctx, "bob@example.com", "Bob", testHash)
	wantErr(t, "second first user", err, metastore.ErrConflict)
	got, err := s.UserByEmail(ctx, "ada@example.com")
	if err != nil || got != u {
		t.Errorf("UserByEmail = %+v, %v; want %+v", got, err, u)
	}
	_, err = s.UserByEmail(ctx, "bob@example.com")
	wantErr(t, "unknown email", err, metastore.ErrNotFound)
}

// TestConcurrentFirstUsers: of many concurrent sign-ups on an empty install,
// exactly one becomes the first user (the table lock serialises them).
func TestConcurrentFirstUsers(t *testing.T) {
	s, _ := newStore(t)
	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Go(func() {
			_, errs[i] = s.CreateFirstUser(t.Context(), fmt.Sprintf("user%d@example.com", i), "U", testHash)
		})
	}
	wg.Wait()
	created := 0
	for _, err := range errs {
		switch {
		case err == nil:
			created++
		case !errors.Is(err, metastore.ErrConflict):
			t.Errorf("unexpected error: %v", err)
		}
	}
	var count int
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM users").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if created != 1 || count != 1 {
		t.Errorf("%d sign-ups succeeded and %d users exist, want exactly 1", created, count)
	}
}

// TestUserConstraintsInSchema: the schema refuses what the identity module
// never sends, as a second line of defence.
func TestUserConstraintsInSchema(t *testing.T) {
	s, clock := newStore(t)
	for _, tc := range []struct{ email, name, hash string }{
		{"Ada@example.com", "Ada", testHash},
		{" ada@example.com", "Ada", testHash},
		{"no-at-sign", "Ada", testHash},
		{"a@b@c", "Ada", testHash},
		{"ada@example.com", "", testHash},
		{"ada@example.com", "Ada", "plain-password"},
		{"ada@example.com", "Ada\x00", testHash},
	} {
		_, err := s.CreateFirstUser(t.Context(), tc.email, tc.name, tc.hash)
		if !errors.Is(err, metastore.ErrInvalid) {
			t.Errorf("CreateFirstUser(%q, %q, %q) = %v, want ErrInvalid", tc.email, tc.name, tc.hash, err)
		}
	}
	mustFirstUser(t, s)
	_, err := s.q.CreateUser(t.Context(), sqlcgen.CreateUserParams{
		Email: "ada@example.com", Name: "Twin", PasswordHash: testHash, CreatedAt: clock.now(),
	})
	if err == nil {
		t.Error("a second user with the same email was stored")
	}
}

func TestSessions(t *testing.T) {
	s, clock := newStore(t)
	ctx := t.Context()
	u := mustFirstUser(t, s)
	h := tokenHash("token-1")
	sess, err := s.CreateSession(ctx, u.ID, h, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := clock.now().Truncate(time.Microsecond)
	if sess.UserID != u.ID || !sess.CreatedAt.Equal(now) || !sess.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Errorf("session = %+v", sess)
	}
	gotS, gotU, err := s.ActiveSession(ctx, h)
	if err != nil || gotS != sess || gotU != u {
		t.Errorf("ActiveSession = %+v, %+v, %v", gotS, gotU, err)
	}
	_, _, err = s.ActiveSession(ctx, tokenHash("other"))
	wantErr(t, "unknown session", err, metastore.ErrNotFound)

	clock.advance(time.Hour - time.Microsecond)
	if _, _, err = s.ActiveSession(ctx, h); err != nil {
		t.Errorf("a session is active until its expiry: %v", err)
	}
	clock.advance(time.Microsecond)
	_, _, err = s.ActiveSession(ctx, h)
	wantErr(t, "expired session", err, metastore.ErrNotFound)

	// A new session of the user deletes the expired one.
	if _, err = s.CreateSession(ctx, u.ID, tokenHash("token-2"), time.Hour); err != nil {
		t.Fatal(err)
	}
	var n int
	if err = s.pool.QueryRow(ctx, "SELECT count(*) FROM sessions WHERE token_hash = $1", h).Scan(&n); err != nil || n != 0 {
		t.Errorf("expired session rows = %d, %v; want them deleted", n, err)
	}

	if err = s.DeleteSession(ctx, tokenHash("token-2")); err != nil {
		t.Fatal(err)
	}
	_, _, err = s.ActiveSession(ctx, tokenHash("token-2"))
	wantErr(t, "deleted session", err, metastore.ErrNotFound)
	if err = s.DeleteSession(ctx, tokenHash("token-2")); err != nil {
		t.Errorf("deleting twice is a no-op: %v", err)
	}
}

func TestSessionStoredHashed(t *testing.T) {
	s, _ := newStore(t)
	u := mustFirstUser(t, s)
	h := tokenHash("the-secret-token")
	if _, err := s.CreateSession(t.Context(), u.ID, h, time.Hour); err != nil {
		t.Fatal(err)
	}
	var stored []byte
	if err := s.pool.QueryRow(t.Context(), "SELECT token_hash FROM sessions").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, h) || bytes.Contains(stored, []byte("the-secret-token")) {
		t.Errorf("stored %x, want the hash only", stored)
	}
}

func TestSessionErrors(t *testing.T) {
	s, _ := newStore(t)
	ctx := t.Context()
	u := mustFirstUser(t, s)
	_, err := s.CreateSession(ctx, u.ID, []byte("short"), time.Hour)
	wantErr(t, "short hash", err, metastore.ErrInvalid)
	_, err = s.CreateSession(ctx, u.ID, tokenHash("t"), 0)
	wantErr(t, "zero ttl", err, metastore.ErrInvalid)
	_, err = s.CreateSession(ctx, uuid.Must(uuid.NewV7()), tokenHash("t"), time.Hour)
	wantErr(t, "unknown user", err, metastore.ErrNotFound)
	if _, err = s.CreateSession(ctx, u.ID, tokenHash("t"), time.Hour); err != nil {
		t.Fatal(err)
	}
	_, err = s.CreateSession(ctx, u.ID, tokenHash("t"), time.Hour)
	wantErr(t, "reused hash", err, metastore.ErrConflict)
}

func TestDeletingAUserDeletesTheirSessions(t *testing.T) {
	s, _ := newStore(t)
	u := mustFirstUser(t, s)
	if _, err := s.CreateSession(t.Context(), u.ID, tokenHash("t"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(t.Context(), "DELETE FROM users WHERE id = $1", u.ID); err != nil {
		t.Fatal(err)
	}
	_, _, err := s.ActiveSession(t.Context(), tokenHash("t"))
	wantErr(t, "session of a deleted user", err, metastore.ErrNotFound)
}

func TestUserStoreReportsDatabaseErrors(t *testing.T) {
	s, _ := newStore(t)
	s.pool.Close()
	ctx := t.Context()
	if _, err := s.AnyUser(ctx); err == nil {
		t.Error("AnyUser on a closed pool: want an error")
	}
	if _, err := s.CreateFirstUser(ctx, "ada@example.com", "Ada", testHash); err == nil || errors.Is(err, metastore.ErrConflict) {
		t.Errorf("CreateFirstUser on a closed pool: %v", err)
	}
	if _, err := s.UserByEmail(ctx, "ada@example.com"); err == nil || errors.Is(err, metastore.ErrNotFound) {
		t.Errorf("UserByEmail on a closed pool: %v", err)
	}
	if _, err := s.CreateSession(ctx, uuid.Nil, tokenHash("t"), time.Hour); err == nil {
		t.Error("CreateSession on a closed pool: want an error")
	}
	if _, _, err := s.ActiveSession(ctx, tokenHash("t")); err == nil || errors.Is(err, metastore.ErrNotFound) {
		t.Errorf("ActiveSession on a closed pool: %v", err)
	}
	if err := s.DeleteSession(ctx, tokenHash("t")); err == nil {
		t.Error("DeleteSession on a closed pool: want an error")
	}
}
