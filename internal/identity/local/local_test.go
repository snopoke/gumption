package local

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/snopoke/gumption/internal/identity"
	"github.com/snopoke/gumption/internal/metastore"
)

// cheap keeps the tests fast; TestDefaultParams covers the real cost.
var cheap = Params{Memory: 64, Time: 1, Threads: 1}

// memStore is an in-memory Store.
type memStore struct {
	mu       sync.Mutex
	users    []metastore.User
	sessions map[string]metastore.Session // by string(token hash)
	ttls     []time.Duration
	err      error // returned by every call when set
	now      time.Time
}

func newMemStore() *memStore {
	return &memStore{sessions: map[string]metastore.Session{}, now: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)}
}

func (m *memStore) AnyUser(context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.users) > 0, m.err
}

func (m *memStore) CreateFirstUser(_ context.Context, email, name, hash string) (metastore.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return metastore.User{}, m.err
	}
	if len(m.users) > 0 {
		return metastore.User{}, metastore.ErrConflict
	}
	u := metastore.User{ID: uuid.New(), Email: email, Name: name, PasswordHash: hash, InstanceAdmin: true, CreatedAt: m.now}
	m.users = append(m.users, u)
	return u, nil
}

func (m *memStore) UserByEmail(_ context.Context, email string) (metastore.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return metastore.User{}, m.err
	}
	for _, u := range m.users {
		if u.Email == email {
			return u, nil
		}
	}
	return metastore.User{}, metastore.ErrNotFound
}

func (m *memStore) CreateSession(_ context.Context, userID uuid.UUID, hash []byte, ttl time.Duration) (metastore.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return metastore.Session{}, m.err
	}
	if len(hash) != metastore.TokenHashLen {
		return metastore.Session{}, metastore.ErrInvalid
	}
	m.ttls = append(m.ttls, ttl)
	s := metastore.Session{ID: uuid.New(), UserID: userID, CreatedAt: m.now, ExpiresAt: m.now.Add(ttl)}
	m.sessions[string(hash)] = s
	return s, nil
}

func (m *memStore) ActiveSession(_ context.Context, hash []byte) (metastore.Session, metastore.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return metastore.Session{}, metastore.User{}, m.err
	}
	s, ok := m.sessions[string(hash)]
	if !ok || !s.ExpiresAt.After(m.now) {
		return metastore.Session{}, metastore.User{}, metastore.ErrNotFound
	}
	for _, u := range m.users {
		if u.ID == s.UserID {
			return s, u, nil
		}
	}
	return metastore.Session{}, metastore.User{}, metastore.ErrNotFound
}

func (m *memStore) DeleteSession(_ context.Context, hash []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	delete(m.sessions, string(hash))
	return nil
}

func newService(t *testing.T, store Store, opts ...Option) *Service {
	t.Helper()
	s, err := New(store, append([]Option{WithParams(cheap)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const pw = "correct horse battery"

func signUp(t *testing.T, s *Service) identity.Session {
	t.Helper()
	sess, err := s.SignUp(context.Background(), "  Ada@Example.COM ", " Ada Lovelace ", pw)
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

func TestFirstSignUpBecomesAdminAndClosesSignUp(t *testing.T) {
	ctx := context.Background()
	store := newMemStore()
	s := newService(t, store)
	if open, err := s.SignUpOpen(ctx); err != nil || !open {
		t.Fatalf("SignUpOpen = %v, %v; want open on an empty install", open, err)
	}
	sess := signUp(t, s)
	if !sess.User.InstanceAdmin || sess.User.Email != "ada@example.com" || sess.User.Name != "Ada Lovelace" {
		t.Errorf("user = %+v, want a trimmed, lowercased instance admin", sess.User)
	}
	if sess.Token == "" || sess.CSRFToken == "" || sess.Token == sess.CSRFToken {
		t.Errorf("session tokens = %q / %q", sess.Token, sess.CSRFToken)
	}
	if !sess.ExpiresAt.Equal(store.now.Add(DefaultSessionTTL)) {
		t.Errorf("expires %v, want %v after login", sess.ExpiresAt, DefaultSessionTTL)
	}
	if open, err := s.SignUpOpen(ctx); err != nil || open {
		t.Error("sign-up still open after the first user")
	}
	if _, err := s.SignUp(ctx, "bob@example.com", "Bob", pw); !errors.Is(err, identity.ErrSignUpClosed) {
		t.Errorf("second sign-up: %v, want ErrSignUpClosed", err)
	}
}

func TestPasswordIsStoredAsArgon2id(t *testing.T) {
	store := newMemStore()
	signUp(t, newService(t, store))
	h := store.users[0].PasswordHash
	if !strings.HasPrefix(h, "$argon2id$v=19$m=64,t=1,p=1$") || strings.Contains(h, pw) {
		t.Errorf("stored hash = %q", h)
	}
	if ok, err := verifyPassword(pw, h); !ok || err != nil {
		t.Errorf("the stored hash does not verify: %v %v", ok, err)
	}
}

func TestSignUpLosesTheRace(t *testing.T) {
	// SignUpOpen said yes, but another sign-up won before CreateFirstUser.
	store := &racingStore{memStore: newMemStore()}
	_, err := newService(t, store).SignUp(context.Background(), "ada@example.com", "Ada", pw)
	if !errors.Is(err, identity.ErrSignUpClosed) {
		t.Errorf("err = %v, want ErrSignUpClosed", err)
	}
}

type racingStore struct{ *memStore }

func (r *racingStore) AnyUser(context.Context) (bool, error) { return false, nil }

func (r *racingStore) CreateFirstUser(context.Context, string, string, string) (metastore.User, error) {
	return metastore.User{}, metastore.ErrConflict
}

func TestSignUpValidates(t *testing.T) {
	s := newService(t, newMemStore())
	long := strings.Repeat("a", 250) + "@example.com"
	for _, tc := range []struct{ email, name, password string }{
		{"not-an-email", "Ada", pw},
		{"a@b@c", "Ada", pw},
		{"ada @example.com", "Ada", pw},
		{"@example.com", "Ada", pw},
		{long, "Ada", pw},
		{"ada@example.com", "   ", pw},
		{"ada@example.com", strings.Repeat("n", MaxNameLen+1), pw},
		{"ada@example.com", "Ada\x00", pw},
		{"ada@example.com", "Ada", "short"},
		{"ada@example.com", "Ada", strings.Repeat("p", MaxPasswordLen+1)},
		{"ada@example.com", "Ada", "\xff\xfe" + pw},
	} {
		if _, err := s.SignUp(context.Background(), tc.email, tc.name, tc.password); !errors.Is(err, identity.ErrInvalid) {
			t.Errorf("SignUp(%q, %q, %q) = %v, want ErrInvalid", tc.email, tc.name, tc.password, err)
		}
	}
	// Bounds are inclusive.
	if _, err := s.SignUp(context.Background(), "ada@example.com", strings.Repeat("n", MaxNameLen), strings.Repeat("p", MinPasswordLen)); err != nil {
		t.Errorf("names of %d and passwords of %d characters are allowed: %v", MaxNameLen, MinPasswordLen, err)
	}
}

func TestSignUpStoreErrors(t *testing.T) {
	down := errors.New("down")
	store := newMemStore()
	store.err = down
	if _, err := newService(t, store).SignUp(context.Background(), "ada@example.com", "Ada", pw); !errors.Is(err, down) {
		t.Errorf("err = %v, want the store's", err)
	}
	if _, err := newService(t, store).SignUpOpen(context.Background()); !errors.Is(err, down) {
		t.Errorf("SignUpOpen err = %v", err)
	}
	inv := &invalidStore{memStore: newMemStore()}
	if _, err := newService(t, inv).SignUp(context.Background(), "ada@example.com", "Ada", pw); !errors.Is(err, identity.ErrInvalid) {
		t.Errorf("a schema rejection is ErrInvalid: %v", err)
	}
	other := &invalidStore{memStore: newMemStore(), err: down}
	if _, err := newService(t, other).SignUp(context.Background(), "ada@example.com", "Ada", pw); !errors.Is(err, down) {
		t.Errorf("err = %v, want the store's", err)
	}
}

type invalidStore struct {
	*memStore
	err error
}

func (i *invalidStore) CreateFirstUser(context.Context, string, string, string) (metastore.User, error) {
	if i.err != nil {
		return metastore.User{}, i.err
	}
	return metastore.User{}, metastore.ErrInvalid
}

func TestLogIn(t *testing.T) {
	ctx := context.Background()
	s := newService(t, newMemStore())
	first := signUp(t, s)
	sess, err := s.LogIn(ctx, "ADA@example.com ", pw)
	if err != nil {
		t.Fatalf("LogIn: %v", err)
	}
	if sess.Token == first.Token || sess.User.ID != first.User.ID {
		t.Errorf("login session = %+v, want a new session of the same user", sess)
	}
	for _, tc := range []struct{ email, password string }{
		{"ada@example.com", pw + "!"},
		{"ada@example.com", ""},
		{"bob@example.com", pw},
		{"not an email", pw},
	} {
		if _, err := s.LogIn(ctx, tc.email, tc.password); !errors.Is(err, identity.ErrUnauthenticated) {
			t.Errorf("LogIn(%q, %q) = %v, want ErrUnauthenticated", tc.email, tc.password, err)
		}
	}
}

func TestLogInSpendsAHashOnUnknownEmails(t *testing.T) {
	store := newMemStore()
	s := newService(t, store)
	if !strings.HasPrefix(s.dummyHash, "$argon2id$") {
		t.Fatalf("dummy hash = %q", s.dummyHash)
	}
	// A dummy hash that cannot be parsed shows LogIn verified against it.
	s.dummyHash = "$argon2id$broken"
	if _, err := s.LogIn(context.Background(), "nobody@example.com", pw); !errors.Is(err, errMalformedHash) {
		t.Errorf("unknown email: err = %v, want the dummy hash to be verified", err)
	}
}

func TestLogInStoreErrors(t *testing.T) {
	store := newMemStore()
	s := newService(t, store)
	signUp(t, s)
	store.err = errors.New("down")
	if _, err := s.LogIn(context.Background(), "ada@example.com", pw); !errors.Is(err, store.err) {
		t.Errorf("err = %v, want the store's", err)
	}
	store.err = nil
	store.users[0].PasswordHash = "$argon2id$corrupt"
	if _, err := s.LogIn(context.Background(), "ada@example.com", pw); !errors.Is(err, errMalformedHash) {
		t.Errorf("corrupt hash: err = %v", err)
	}
}

func TestAuthenticateAndLogOut(t *testing.T) {
	ctx := context.Background()
	store := newMemStore()
	s := newService(t, store)
	sess := signUp(t, s)
	p, err := s.Authenticate(ctx, sess.Token)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Authenticated() || p.User().ID != sess.User.ID || p.CSRFToken() != sess.CSRFToken || !p.SessionExpiresAt().Equal(sess.ExpiresAt) {
		t.Errorf("principal = %+v", p)
	}
	if err := p.CheckCSRF(sess.CSRFToken); err != nil {
		t.Errorf("CSRF of the session: %v", err)
	}
	for _, bad := range []string{"", "short", sess.Token + "A", strings.Repeat("!", tokenLen), strings.Repeat("A", tokenLen)} {
		if _, err := s.Authenticate(ctx, bad); !errors.Is(err, identity.ErrUnauthenticated) {
			t.Errorf("Authenticate(%q) = %v", bad, err)
		}
	}
	if err := s.LogOut(ctx, "malformed"); err != nil {
		t.Errorf("LogOut of a malformed token: %v", err)
	}
	if err := s.LogOut(ctx, sess.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, sess.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("after logout: %v", err)
	}
}

func TestSessionsExpire(t *testing.T) {
	ctx := context.Background()
	store := newMemStore()
	s := newService(t, store, WithSessionTTL(time.Hour))
	sess := signUp(t, s)
	if store.ttls[0] != time.Hour {
		t.Errorf("ttl = %v", store.ttls[0])
	}
	store.now = store.now.Add(time.Hour)
	if _, err := s.Authenticate(ctx, sess.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("expired session: %v", err)
	}
}

func TestAuthenticateStoreError(t *testing.T) {
	store := newMemStore()
	s := newService(t, store)
	sess := signUp(t, s)
	store.err = errors.New("down")
	if _, err := s.Authenticate(context.Background(), sess.Token); !errors.Is(err, store.err) || errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("err = %v, want the store's (a 503, not a 401)", err)
	}
	if err := s.LogOut(context.Background(), sess.Token); !errors.Is(err, store.err) {
		t.Errorf("LogOut err = %v", err)
	}
	store.err = nil
	store.sessions = map[string]metastore.Session{}
	if _, err := s.LogIn(context.Background(), "ada@example.com", pw); err != nil {
		t.Fatal(err)
	}
}

func TestCSRFTokenIsBoundToTheSession(t *testing.T) {
	a, b := csrfToken("token-a"), csrfToken("token-b")
	if a == b || a != csrfToken("token-a") || len(a) != 43 {
		t.Errorf("csrf tokens %q, %q: want deterministic per session and different across sessions", a, b)
	}
}

func TestTokensAreRandom(t *testing.T) {
	s := newService(t, newMemStore())
	sess := signUp(t, s)
	other, err := s.LogIn(context.Background(), "ada@example.com", pw)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Token == other.Token || len(sess.Token) != tokenLen {
		t.Errorf("tokens %q and %q", sess.Token, other.Token)
	}
}

func TestRandomFailure(t *testing.T) {
	if _, err := New(newMemStore(), WithParams(cheap), WithRandom(bytes.NewReader(nil))); err == nil {
		t.Error("New with an empty random source must fail (dummy hash salt)")
	}
	// Enough random for the dummy salt and the user's salt, not the token.
	s := newService(t, newMemStore(), WithRandom(bytes.NewReader(make([]byte, 2*saltLen))))
	if _, err := s.SignUp(context.Background(), "ada@example.com", "Ada", pw); err == nil {
		t.Error("SignUp must fail when no token can be drawn")
	}
	// Enough only for the dummy salt: the password salt fails.
	s = newService(t, newMemStore(), WithRandom(bytes.NewReader(make([]byte, saltLen))))
	if _, err := s.SignUp(context.Background(), "ada@example.com", "Ada", pw); err == nil {
		t.Error("SignUp must fail when no salt can be drawn")
	}
}

func TestSessionStoreRejection(t *testing.T) {
	store := &sessionFails{memStore: newMemStore()}
	if _, err := newService(t, store).SignUp(context.Background(), "ada@example.com", "Ada", pw); !errors.Is(err, metastore.ErrConflict) {
		t.Errorf("err = %v", err)
	}
}

type sessionFails struct{ *memStore }

func (sessionFails) CreateSession(context.Context, uuid.UUID, []byte, time.Duration) (metastore.Session, error) {
	return metastore.Session{}, metastore.ErrConflict
}

func TestHashingWaitsForASlot(t *testing.T) {
	s := newService(t, newMemStore())
	for range maxConcurrentHashes {
		s.slots <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := s.SignUp(ctx, "ada@example.com", "Ada", pw); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("sign-up with no free slot: %v", err)
	}
	if _, err := s.LogIn(ctx, "ada@example.com", pw); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("login with no free slot: %v", err)
	}
	<-s.slots
	if _, err := s.SignUp(context.Background(), "ada@example.com", "Ada", pw); err != nil {
		t.Errorf("a freed slot is used: %v", err)
	}
}

func TestDefaultParams(t *testing.T) {
	h, err := hashPassword(pw, DefaultParams, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("hash = %q, want OWASP's minimum argon2id parameters", h)
	}
	if ok, verr := verifyPassword(pw, h); !ok || verr != nil {
		t.Errorf("verify: %v %v", ok, verr)
	}
	if ok, verr := verifyPassword(pw+"x", h); ok || verr != nil {
		t.Errorf("wrong password verified: %v %v", ok, verr)
	}
	s, err := New(newMemStore())
	if err != nil || s.params != DefaultParams || s.ttl != DefaultSessionTTL {
		t.Errorf("New defaults: %+v, %v", s, err)
	}
}

func TestParseHashRejectsMalformed(t *testing.T) {
	good, err := hashPassword(pw, cheap, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(good, "$")
	salt, key := parts[4], parts[5]
	for _, h := range []string{
		"",
		"plain",
		"$argon2i$v=19$m=64,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=16$m=64,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=x$m=64,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=1$" + salt + "$" + key,
		"$argon2id$v=19$m=0,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=2000000,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=0,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=99,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=1,p=0$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=1,p=1$!!$" + key,
		"$argon2id$v=19$m=64,t=1,p=1$AAAA$" + key,
		"$argon2id$v=19$m=64,t=1,p=1$" + salt + "$AAAA",
		"$argon2id$v=19$m=64,t=1,p=1$" + salt + "$" + key + "$extra",
		"x$argon2id$v=19$m=64,t=1,p=1$" + salt + "$" + key,
	} {
		if _, err := verifyPassword(pw, h); !errors.Is(err, errMalformedHash) {
			t.Errorf("verify(%q) = %v, want errMalformedHash", h, err)
		}
	}
}
