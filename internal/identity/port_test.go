package identity_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/snopoke/gumption/internal/identity"
)

var (
	project = uuid.MustParse("0193e8a4-0000-7000-8000-0000000000aa")
	userID  = uuid.MustParse("0193e8a4-0000-7000-8000-000000000001")
)

func principal(admin bool) identity.Principal {
	return identity.SessionPrincipal(identity.Session{
		Token: "t", CSRFToken: "csrf", ExpiresAt: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		User: identity.User{ID: userID, Email: "ada@example.com", Name: "Ada", InstanceAdmin: admin},
	})
}

func TestAuthorize(t *testing.T) {
	anon, member, admin := identity.Principal{}, principal(false), principal(true)
	for _, tc := range []struct {
		name    string
		p       identity.Principal
		action  identity.Action
		project uuid.UUID
		want    error
	}{
		{"public, anonymous", anon, identity.ActionPublic, uuid.Nil, nil},
		{"public, user", member, identity.ActionPublic, uuid.Nil, nil},
		{"own session, anonymous", anon, identity.ActionSessionRead, uuid.Nil, identity.ErrUnauthenticated},
		{"own session, user", member, identity.ActionSessionRead, uuid.Nil, nil},
		{"logout, user", member, identity.ActionSessionDelete, uuid.Nil, nil},
		{"unknown action, anonymous", anon, "projects:create", uuid.Nil, identity.ErrUnauthenticated},
		{"unknown action, user", member, "projects:create", uuid.Nil, identity.ErrForbidden},
		{"project action, user", member, "ingest-keys:read", project, identity.ErrForbidden},
		{"unknown action, admin", admin, "projects:create", uuid.Nil, nil},
		{"project action, admin", admin, "ingest-keys:read", project, nil},
	} {
		err := identity.Authorize(tc.p, tc.action, tc.project)
		if tc.want == nil && err != nil || tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("%s: Authorize = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestForbiddenNamesTheProject(t *testing.T) {
	err := identity.Authorize(principal(false), "ingest-keys:read", project)
	if err == nil || !strings.Contains(err.Error(), project.String()) {
		t.Errorf("err = %v, want it to name the project", err)
	}
}

func TestPrincipal(t *testing.T) {
	var anon identity.Principal
	if anon.Authenticated() || anon.CSRFToken() != "" || !anon.SessionExpiresAt().IsZero() || anon.User().ID != uuid.Nil {
		t.Errorf("zero principal is not anonymous: %+v", anon)
	}
	p := principal(false)
	if !p.Authenticated() || p.User().Email != "ada@example.com" || p.CSRFToken() != "csrf" || p.SessionExpiresAt().IsZero() {
		t.Errorf("session principal = %+v", p)
	}
}

func TestCheckCSRF(t *testing.T) {
	p := principal(false)
	if err := p.CheckCSRF("csrf"); err != nil {
		t.Errorf("right token: %v", err)
	}
	for _, bad := range []string{"", "csr", "csrf ", "CSRF"} {
		if err := p.CheckCSRF(bad); !errors.Is(err, identity.ErrForbidden) {
			t.Errorf("token %q: %v, want ErrForbidden", bad, err)
		}
	}
	var anon identity.Principal
	if err := anon.CheckCSRF(""); err != nil {
		t.Errorf("a principal not from the cookie has no CSRF risk: %v", err)
	}
	noToken := identity.SessionPrincipal(identity.Session{User: identity.User{ID: userID}})
	if err := noToken.CheckCSRF(""); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a cookie session without a CSRF token must refuse every header: %v", err)
	}
}

func TestActions(t *testing.T) {
	acts := identity.Actions()
	seen := make(map[identity.Action]bool)
	for _, a := range acts {
		if seen[a] {
			t.Errorf("duplicate action %q", a)
		}
		seen[a] = true
	}
	for _, a := range []identity.Action{identity.ActionPublic, identity.ActionSessionRead, identity.ActionSessionDelete} {
		if !seen[a] {
			t.Errorf("Actions() lacks %q", a)
		}
	}
}
