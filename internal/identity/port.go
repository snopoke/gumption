// Package identity is the public interface (port) of the identity module.
// It owns: Users, sessions, invites, API tokens, project membership,
// authorisation checks.
//
// The port holds the Service the api calls to sign up, log in and
// authenticate requests, the Principal a request acts as, and Authorize, the
// only authorisation check (docs/design.md -> Access model). The password
// and session implementation lives in internal/identity/local.
// Implementations live in subpackages of internal/identity/, which only this
// module and cmd/gumption may import
// (docs/adr/0002-module-ports-and-implementations.md). Read AGENTS.md in
// this directory before changing the module.
package identity

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Errors the module returns, wrapped with detail; test with errors.Is.
var (
	// ErrUnauthenticated: no valid credentials (no session, an unknown or
	// expired one, or a wrong email or password; the caller cannot tell which).
	ErrUnauthenticated = errors.New("identity: unauthenticated")
	// ErrForbidden: the principal may not do this, or a CSRF check failed.
	ErrForbidden = errors.New("identity: forbidden")
	// ErrSignUpClosed: a user exists, so sign-up needs an invite.
	ErrSignUpClosed = errors.New("identity: sign-up is closed")
	// ErrInvalid: an input breaks a rule (email, name or password).
	ErrInvalid = errors.New("identity: invalid")
)

// User is a person who logs in, as the API shows them.
type User struct {
	ID            uuid.UUID
	Email         string
	Name          string
	InstanceAdmin bool
	CreatedAt     time.Time
}

// Session is a browser session just started or found. Token goes in the
// HTTP-only session cookie; CSRFToken goes to the client, which sends it in
// the X-CSRF-Token header on unsafe requests.
type Session struct {
	Token     string
	CSRFToken string
	ExpiresAt time.Time
	User      User
}

// Principal is who a request acts as. The zero Principal is anonymous. Its
// fields are unexported so that only Authorize reads the roles: no other
// module checks them (docs/design.md -> Access model).
type Principal struct {
	user      User
	csrfToken string
	expiresAt time.Time
	viaCookie bool
}

// SessionPrincipal is the principal of a request authenticated by the
// session cookie. Only implementations of Service call it.
func SessionPrincipal(s Session) Principal {
	return Principal{user: s.User, csrfToken: s.CSRFToken, expiresAt: s.ExpiresAt, viaCookie: true}
}

// Authenticated reports whether the principal is a user (not anonymous).
func (p Principal) Authenticated() bool { return p.user.ID != uuid.Nil }

// User returns the principal's user; the zero User when anonymous. Use it to
// show the user, never to decide what they may do: that is Authorize.
func (p Principal) User() User { return p.user }

// SessionExpiresAt is when the principal's session ends (zero if none).
func (p Principal) SessionExpiresAt() time.Time { return p.expiresAt }

// CSRFToken is the token unsafe requests authenticated by the session cookie
// must send in the X-CSRF-Token header; "" when the principal did not come
// from the cookie.
func (p Principal) CSRFToken() string { return p.csrfToken }

// CheckCSRF returns ErrForbidden unless the principal did not come from the
// session cookie (no CSRF risk) or header equals its CSRF token. The
// comparison takes constant time.
func (p Principal) CheckCSRF(header string) error {
	if !p.viaCookie {
		return nil
	}
	if p.csrfToken == "" || subtle.ConstantTimeCompare([]byte(header), []byte(p.csrfToken)) != 1 {
		return fmt.Errorf("%w: missing or wrong X-CSRF-Token header", ErrForbidden)
	}
	return nil
}

// Action is what an operation needs permission for: the operation's
// x-permission in api/openapi.yaml (`public` or `<resource>:<action>`).
type Action string

// Actions the API declares so far. Every x-permission in api/openapi.yaml
// is one of these (TestEveryPermissionIsAnAction in internal/api/server).
const (
	// ActionPublic needs no principal: probes, sign-up, login.
	ActionPublic Action = "public"
	// ActionSessionRead and ActionSessionDelete act on the caller's own
	// session, so every authenticated user may do them.
	ActionSessionRead   Action = "session:read"
	ActionSessionDelete Action = "session:delete"
)

// Actions returns every action Authorize knows.
func Actions() []Action {
	return []Action{ActionPublic, ActionSessionRead, ActionSessionDelete}
}

// selfActions are what any authenticated user may do to themselves.
var selfActions = []Action{ActionSessionRead, ActionSessionDelete}

// Authorize is the only authorisation check (docs/design.md -> Access
// model): it returns nil if p may do action in project (uuid.Nil for an
// action outside any project), ErrUnauthenticated for an anonymous principal
// on a non-public action, and ErrForbidden otherwise. Instance admins may do
// everything. Project roles arrive with invites (m3-007); until then a user
// who is not an instance admin may do only what concerns themselves, and is
// denied every unknown action.
func Authorize(p Principal, action Action, project uuid.UUID) error {
	if action == ActionPublic {
		return nil
	}
	if !p.Authenticated() {
		return fmt.Errorf("%w: %s needs a session or token", ErrUnauthenticated, action)
	}
	if p.user.InstanceAdmin || slices.Contains(selfActions, action) {
		return nil
	}
	if project != uuid.Nil {
		return fmt.Errorf("%w: %s on project %s", ErrForbidden, action, project)
	}
	return fmt.Errorf("%w: %s", ErrForbidden, action)
}

// Service signs users up, logs them in and out, and authenticates requests.
type Service interface {
	// SignUpOpen reports whether sign-up is open: no user exists yet.
	SignUpOpen(ctx context.Context) (bool, error)
	// SignUp creates the first user, as instance admin, and starts their
	// session. ErrSignUpClosed once a user exists; ErrInvalid if the email,
	// name or password breaks a rule.
	SignUp(ctx context.Context, email, name, password string) (Session, error)
	// LogIn checks the email and password and starts a session;
	// ErrUnauthenticated if either is wrong.
	LogIn(ctx context.Context, email, password string) (Session, error)
	// Authenticate returns the principal of a session token (the cookie's
	// value); ErrUnauthenticated if it is unknown or expired.
	Authenticate(ctx context.Context, sessionToken string) (Principal, error)
	// LogOut ends the session of the token. Ending an unknown session is a
	// no-op.
	LogOut(ctx context.Context, sessionToken string) error
}
