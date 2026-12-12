// Package local is the built-in identity.Service: email and password
// accounts (argon2id) and browser sessions kept in the metastore. It is an
// implementation of the identity module; only internal/identity and
// cmd/gumption may import it (ADR 0002).
package local

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/snopoke/gumption/internal/identity"
	"github.com/snopoke/gumption/internal/metastore"
)

// Rules for what users type, in characters.
const (
	MinPasswordLen = 12
	MaxPasswordLen = 256
	MaxEmailLen    = 254
	MaxNameLen     = 200
)

// DefaultSessionTTL is how long a session lasts after login: it does not
// slide, so a stolen cookie stops working within this time.
const DefaultSessionTTL = 14 * 24 * time.Hour

// maxConcurrentHashes bounds the argon2id computations running at once: each
// takes Params.Memory, so a burst of logins cannot exhaust the server's memory.
const maxConcurrentHashes = 4

// Store is what the service needs from the metastore.
type Store interface {
	metastore.UserStore
	metastore.SessionStore
}

// Service implements identity.Service.
type Service struct {
	store  Store
	params Params
	ttl    time.Duration
	rand   io.Reader
	slots  chan struct{}
	// dummyHash is verified when a login names no user, so that a wrong
	// email takes as long as a wrong password.
	dummyHash string
}

var _ identity.Service = (*Service)(nil)

// Option configures a Service.
type Option func(*Service)

// WithParams sets the argon2id cost of new password hashes (default
// DefaultParams). Tests use cheaper ones.
func WithParams(p Params) Option { return func(s *Service) { s.params = p } }

// WithSessionTTL sets how long sessions last (default DefaultSessionTTL).
func WithSessionTTL(ttl time.Duration) Option { return func(s *Service) { s.ttl = ttl } }

// WithRandom sets the source of salts and session tokens (default
// crypto/rand). Only tests change it.
func WithRandom(r io.Reader) Option { return func(s *Service) { s.rand = r } }

// New returns a Service on store.
func New(store Store, opts ...Option) (*Service, error) {
	s := &Service{
		store:  store,
		params: DefaultParams,
		ttl:    DefaultSessionTTL,
		rand:   rand.Reader,
		slots:  make(chan struct{}, maxConcurrentHashes),
	}
	for _, o := range opts {
		o(s)
	}
	dummy, err := hashPassword("gumption dummy password", s.params, s.rand)
	if err != nil {
		return nil, err
	}
	s.dummyHash = dummy
	return s, nil
}

// SignUpOpen implements identity.Service.
func (s *Service) SignUpOpen(ctx context.Context) (bool, error) {
	anyUser, err := s.store.AnyUser(ctx)
	if err != nil {
		return false, err
	}
	return !anyUser, nil
}

// SignUp implements identity.Service.
func (s *Service) SignUp(ctx context.Context, email, name, password string) (identity.Session, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return identity.Session{}, err
	}
	name = strings.TrimSpace(name)
	if err = ValidateName(name); err != nil {
		return identity.Session{}, err
	}
	if err = ValidatePassword(password); err != nil {
		return identity.Session{}, err
	}
	// Fail fast, before the costly hash; CreateFirstUser decides for real.
	open, err := s.SignUpOpen(ctx)
	if err != nil {
		return identity.Session{}, err
	}
	if !open {
		return identity.Session{}, closedError()
	}
	hash, err := s.hash(ctx, password)
	if err != nil {
		return identity.Session{}, err
	}
	u, err := s.store.CreateFirstUser(ctx, email, name, hash)
	switch {
	case errors.Is(err, metastore.ErrConflict):
		return identity.Session{}, closedError()
	case errors.Is(err, metastore.ErrInvalid):
		return identity.Session{}, fmt.Errorf("%w: %w", identity.ErrInvalid, err)
	case err != nil:
		return identity.Session{}, err
	}
	return s.startSession(ctx, u)
}

func closedError() error {
	return fmt.Errorf("%w: this install already has a user; ask an admin for an invite", identity.ErrSignUpClosed)
}

// LogIn implements identity.Service. A wrong email costs one argon2id
// verification, like a wrong password, so the time taken does not tell
// whether an account exists.
func (s *Service) LogIn(ctx context.Context, email, password string) (identity.Session, error) {
	u, found, err := s.findUser(ctx, email)
	if err != nil {
		return identity.Session{}, err
	}
	hash := s.dummyHash
	if found {
		hash = u.PasswordHash
	}
	ok, err := s.verify(ctx, password, hash)
	if err != nil {
		return identity.Session{}, err
	}
	if !ok || !found {
		return identity.Session{}, fmt.Errorf("%w: wrong email or password", identity.ErrUnauthenticated)
	}
	return s.startSession(ctx, u)
}

// findUser returns the user with this email; found is false when there is
// none or the email is malformed.
func (s *Service) findUser(ctx context.Context, email string) (u metastore.User, found bool, err error) {
	email, ok := normalizeEmail(email)
	if !ok {
		return metastore.User{}, false, nil
	}
	u, err = s.store.UserByEmail(ctx, email)
	if errors.Is(err, metastore.ErrNotFound) {
		return metastore.User{}, false, nil
	}
	if err != nil {
		return metastore.User{}, false, err
	}
	return u, true, nil
}

// Authenticate implements identity.Service.
func (s *Service) Authenticate(ctx context.Context, token string) (identity.Principal, error) {
	tokenHash, ok := hashToken(token)
	if !ok {
		return identity.Principal{}, fmt.Errorf("%w: not a session token", identity.ErrUnauthenticated)
	}
	sess, u, err := s.store.ActiveSession(ctx, tokenHash)
	if errors.Is(err, metastore.ErrNotFound) {
		return identity.Principal{}, fmt.Errorf("%w: unknown or expired session", identity.ErrUnauthenticated)
	}
	if err != nil {
		return identity.Principal{}, err
	}
	return identity.SessionPrincipal(identity.Session{
		Token:     token,
		CSRFToken: csrfToken(token),
		ExpiresAt: sess.ExpiresAt,
		User:      publicUser(u),
	}), nil
}

// LogOut implements identity.Service.
func (s *Service) LogOut(ctx context.Context, token string) error {
	tokenHash, ok := hashToken(token)
	if !ok {
		return nil
	}
	return s.store.DeleteSession(ctx, tokenHash)
}

func (s *Service) startSession(ctx context.Context, u metastore.User) (identity.Session, error) {
	token, err := newToken(s.rand)
	if err != nil {
		return identity.Session{}, err
	}
	tokenHash, _ := hashToken(token)
	sess, err := s.store.CreateSession(ctx, u.ID, tokenHash, s.ttl)
	if err != nil {
		return identity.Session{}, err
	}
	return identity.Session{Token: token, CSRFToken: csrfToken(token), ExpiresAt: sess.ExpiresAt, User: publicUser(u)}, nil
}

// hash and verify run argon2id in one of the bounded slots.
func (s *Service) hash(ctx context.Context, password string) (string, error) {
	if err := s.acquire(ctx); err != nil {
		return "", err
	}
	defer s.release()
	return hashPassword(password, s.params, s.rand)
}

func (s *Service) verify(ctx context.Context, password, hash string) (bool, error) {
	if err := s.acquire(ctx); err != nil {
		return false, err
	}
	defer s.release()
	return verifyPassword(password, hash)
}

func (s *Service) acquire(ctx context.Context) error {
	select {
	case s.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("identity: waiting to hash a password: %w", ctx.Err())
	}
}

func (s *Service) release() { <-s.slots }

func publicUser(u metastore.User) identity.User {
	return identity.User{ID: u.ID, Email: u.Email, Name: u.Name, InstanceAdmin: u.InstanceAdmin, CreatedAt: u.CreatedAt}
}

// A session token is tokenBytes random bytes in unpadded base64url.
const (
	tokenBytes = 32
	tokenLen   = 43
)

func newToken(r io.Reader) (string, error) {
	b := make([]byte, tokenBytes)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", fmt.Errorf("identity: session token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// hashToken returns what the store keeps for token, or false if token does
// not have the shape newToken gives (so it is refused without a query).
func hashToken(token string) ([]byte, bool) {
	if len(token) != tokenLen {
		return nil, false
	}
	if b, err := base64.RawURLEncoding.Strict().DecodeString(token); err != nil || len(b) != tokenBytes {
		return nil, false
	}
	sum := sha256.Sum256([]byte(token))
	return sum[:], true
}

// csrfToken derives the session's CSRF token from its secret token (an
// HMAC-based synchronizer token, OWASP CSRF Prevention Cheat Sheet): only a
// holder of the cookie's value can compute it, and a cross-site page cannot
// read it from a response.
func csrfToken(token string) string {
	m := hmac.New(sha256.New, []byte(token))
	m.Write([]byte("gumption csrf v1"))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)

// NormalizeEmail trims and lowercases email and checks its shape: one `@`
// with text on both sides, no spaces or control characters, at most
// MaxEmailLen characters. It returns an identity.ErrInvalid error otherwise.
func NormalizeEmail(email string) (string, error) {
	email, ok := normalizeEmail(email)
	if !ok {
		return "", fmt.Errorf("%w: email must look like name@example.com, at most %d characters", identity.ErrInvalid, MaxEmailLen)
	}
	return email, nil
}

func normalizeEmail(email string) (string, bool) {
	email = strings.ToLower(strings.TrimSpace(email))
	n := utf8.RuneCountInString(email)
	return email, n >= 3 && n <= MaxEmailLen && utf8.ValidString(email) && emailPattern.MatchString(email) && !hasControl(email)
}

// ValidateName returns an identity.ErrInvalid error unless name has 1 to
// MaxNameLen characters and no control characters.
func ValidateName(name string) error {
	if n := utf8.RuneCountInString(name); n == 0 || n > MaxNameLen || !utf8.ValidString(name) || hasControl(name) {
		return fmt.Errorf("%w: name must have 1-%d characters, without control characters", identity.ErrInvalid, MaxNameLen)
	}
	return nil
}

// ValidatePassword returns an identity.ErrInvalid error unless password is
// valid UTF-8 of MinPasswordLen to MaxPasswordLen characters.
func ValidatePassword(password string) error {
	if n := utf8.RuneCountInString(password); n < MinPasswordLen || n > MaxPasswordLen || !utf8.ValidString(password) {
		return fmt.Errorf("%w: password must have %d-%d characters", identity.ErrInvalid, MinPasswordLen, MaxPasswordLen)
	}
	return nil
}

func hasControl(s string) bool { return strings.ContainsFunc(s, unicode.IsControl) }
