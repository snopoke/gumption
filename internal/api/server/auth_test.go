package server_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/snopoke/gumption/internal/api/gen"
	"github.com/snopoke/gumption/internal/api/server"
	"github.com/snopoke/gumption/internal/identity"
)

// fakeAuth is an identity.Service with one user and one known session token.
type fakeAuth struct {
	open      bool
	err       error // returned by every method when set
	admin     bool
	loggedOut []string
}

const (
	goodToken = "good-session-token"
	goodCSRF  = "good-csrf"
	password  = "correct horse battery"
)

var fakeUser = identity.User{
	ID: uuid.MustParse("0193e8a4-0000-7000-8000-000000000001"), Email: "ada@example.com", Name: "Ada",
	CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
}

func (f *fakeAuth) session() identity.Session {
	u := fakeUser
	u.InstanceAdmin = f.admin
	return identity.Session{Token: goodToken, CSRFToken: goodCSRF, ExpiresAt: time.Now().Add(time.Hour).UTC().Truncate(time.Second), User: u}
}

func (f *fakeAuth) SignUpOpen(context.Context) (bool, error) { return f.open, f.err }

func (f *fakeAuth) SignUp(_ context.Context, email, name, pw string) (identity.Session, error) {
	switch {
	case f.err != nil:
		return identity.Session{}, f.err
	case !f.open:
		return identity.Session{}, identity.ErrSignUpClosed
	case len(pw) < 12 || name == "" || !strings.Contains(email, "@"):
		return identity.Session{}, errors.Join(identity.ErrInvalid, errors.New("bad field"))
	}
	f.admin = true
	return f.session(), nil
}

func (f *fakeAuth) LogIn(_ context.Context, email, pw string) (identity.Session, error) {
	if f.err != nil {
		return identity.Session{}, f.err
	}
	if email != fakeUser.Email || pw != password {
		return identity.Session{}, identity.ErrUnauthenticated
	}
	return f.session(), nil
}

func (f *fakeAuth) Authenticate(_ context.Context, token string) (identity.Principal, error) {
	if f.err != nil {
		return identity.Principal{}, f.err
	}
	if token != goodToken {
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	return identity.SessionPrincipal(f.session()), nil
}

func (f *fakeAuth) LogOut(_ context.Context, token string) error {
	f.loggedOut = append(f.loggedOut, token)
	return f.err
}

var _ identity.Service = (*fakeAuth)(nil)

func jsonRequest(method, path, body string) *http.Request {
	r := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func withSession(r *http.Request, csrf string) *http.Request {
	r.AddCookie(&http.Cookie{Name: server.SessionCookie, Value: goodToken, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	if csrf != "" {
		r.Header.Set(server.CSRFHeader, csrf)
	}
	return r
}

// cookieOf parses the response's session cookie.
func cookieOf(t *testing.T, h http.Header) *http.Cookie {
	t.Helper()
	cs := (&http.Response{Header: h}).Cookies()
	if len(cs) != 1 || cs[0].Name != server.SessionCookie {
		t.Fatalf("Set-Cookie = %q, want one %s cookie", h.Values("Set-Cookie"), server.SessionCookie)
	}
	return cs[0]
}

func TestAuthSetup(t *testing.T) {
	c := loadContract(t)
	for _, open := range []bool{true, false} {
		res := c.do(t, server.New(server.Options{Auth: &fakeAuth{open: open}}), get("/api/v1/auth/setup"))
		if res.status != http.StatusOK || decode[gen.AuthSetup](t, res.body).SignupOpen != open {
			t.Errorf("open=%v: %d %s", open, res.status, res.body)
		}
	}
	for name, opts := range map[string]server.Options{
		"store down": {Auth: &fakeAuth{err: errors.New("pg down at 10.0.0.1")}},
		"no service": {},
	} {
		res := c.do(t, server.New(opts), get("/api/v1/auth/setup"))
		if res.status != http.StatusServiceUnavailable || strings.Contains(string(res.body), "10.0.0.1") {
			t.Errorf("%s: %d %s, want 503 without the cause", name, res.status, res.body)
		}
	}
}

func TestSignUpStartsASession(t *testing.T) {
	c := loadContract(t)
	f := &fakeAuth{open: true}
	res := c.do(t, server.New(server.Options{Auth: f}), jsonRequest(http.MethodPost, "/api/v1/auth/signup",
		`{"email":"ada@example.com","name":"Ada","password":"`+password+`"}`))
	if res.status != http.StatusCreated {
		t.Fatalf("status = %d: %s", res.status, res.body)
	}
	got := decode[gen.Session](t, res.body)
	if !got.User.InstanceAdmin || got.User.Email != fakeUser.Email || got.CsrfToken == nil || *got.CsrfToken != goodCSRF {
		t.Errorf("body = %s", res.body)
	}
	ck := cookieOf(t, res.header)
	if ck.Value != goodToken || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" || ck.Secure {
		t.Errorf("cookie = %+v, want HttpOnly, SameSite=Lax, Path=/, not Secure over plain HTTP", ck)
	}
	if ck.MaxAge <= 0 || ck.MaxAge > 3600 {
		t.Errorf("cookie Max-Age = %d, want the session's remaining hour", ck.MaxAge)
	}
}

func TestSessionCookieIsSecureOverHTTPS(t *testing.T) {
	h := server.New(server.Options{Auth: &fakeAuth{}})
	body := `{"email":"ada@example.com","password":"` + password + `"}`
	viaProxy := jsonRequest(http.MethodPost, "/api/v1/auth/login", body)
	viaProxy.Header.Set("X-Forwarded-Proto", "https")
	direct := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "https://gumption.example/api/v1/auth/login", strings.NewReader(body))
	direct.Header.Set("Content-Type", "application/json")
	for name, req := range map[string]*http.Request{"proxy": viaProxy, "tls": direct} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !cookieOf(t, rec.Header()).Secure {
			t.Errorf("%s: status %d, cookie not Secure: %q", name, rec.Code, rec.Header().Values("Set-Cookie"))
		}
	}
}

func TestSignUpErrors(t *testing.T) {
	c := loadContract(t)
	good := `{"email":"ada@example.com","name":"Ada","password":"` + password + `"}`
	for _, tc := range []struct {
		name   string
		auth   identity.Service
		body   string
		ctype  string
		status int
	}{
		{"closed", &fakeAuth{}, good, "application/json", http.StatusForbidden},
		{"invalid", &fakeAuth{open: true}, `{"email":"ada@example.com","name":"Ada","password":"short"}`, "application/json", http.StatusBadRequest},
		{"not json", &fakeAuth{open: true}, `{`, "application/json", http.StatusBadRequest},
		{"form post", &fakeAuth{open: true}, "email=a", "application/x-www-form-urlencoded", http.StatusUnsupportedMediaType},
		{"text/plain", &fakeAuth{open: true}, good, "text/plain", http.StatusUnsupportedMediaType},
		{"store down", &fakeAuth{open: true, err: errors.New("pg down at 10.0.0.1")}, good, "application/json", http.StatusServiceUnavailable},
		{"no service", nil, good, "application/json", http.StatusServiceUnavailable},
	} {
		req := jsonRequest(http.MethodPost, "/api/v1/auth/signup", tc.body)
		req.Header.Set("Content-Type", tc.ctype)
		var auth identity.Service
		if tc.auth != nil {
			auth = tc.auth
		}
		res := c.do(t, server.New(server.Options{Auth: auth}), req)
		if res.status != tc.status {
			t.Errorf("%s: status = %d, want %d: %s", tc.name, res.status, tc.status, res.body)
		}
		if strings.Contains(string(res.body), "10.0.0.1") {
			t.Errorf("%s: body shows the internal cause: %s", tc.name, res.body)
		}
		if len(res.header.Values("Set-Cookie")) != 0 {
			t.Errorf("%s: a failed sign-up set a cookie", tc.name)
		}
	}
}

func TestLogIn(t *testing.T) {
	c := loadContract(t)
	h := server.New(server.Options{Auth: &fakeAuth{}})
	res := c.do(t, h, jsonRequest(http.MethodPost, "/api/v1/auth/login", `{"email":"ada@example.com","password":"`+password+`"}`))
	if res.status != http.StatusOK || cookieOf(t, res.header).Value != goodToken {
		t.Fatalf("status = %d: %s", res.status, res.body)
	}
	for _, body := range []string{
		`{"email":"ada@example.com","password":"wrong password!"}`,
		`{"email":"bob@example.com","password":"` + password + `"}`,
	} {
		res := c.do(t, h, jsonRequest(http.MethodPost, "/api/v1/auth/login", body))
		if res.status != http.StatusUnauthorized || len(res.header.Values("Set-Cookie")) != 0 {
			t.Errorf("%s: status = %d, cookie %q", body, res.status, res.header.Values("Set-Cookie"))
		}
		if got := decode[gen.Problem](t, res.body); got.Detail == nil || *got.Detail != "wrong email or password" {
			t.Errorf("detail = %v, want the same answer for a wrong email and a wrong password", got.Detail)
		}
	}
	down := server.New(server.Options{Auth: &fakeAuth{err: errors.New("down")}})
	if res := c.do(t, down, jsonRequest(http.MethodPost, "/api/v1/auth/login", `{"email":"a@b.c","password":"x"}`)); res.status != http.StatusServiceUnavailable {
		t.Errorf("store down: status = %d", res.status)
	}
	if res := c.do(t, server.New(server.Options{}), jsonRequest(http.MethodPost, "/api/v1/auth/login", `{"email":"a@b.c","password":"x"}`)); res.status != http.StatusServiceUnavailable {
		t.Errorf("no service: status = %d", res.status)
	}
}

func TestGetSession(t *testing.T) {
	c := loadContract(t)
	h := server.New(server.Options{Auth: &fakeAuth{}})
	res := c.do(t, h, withSession(get("/api/v1/auth/session"), ""))
	if res.status != http.StatusOK {
		t.Fatalf("status = %d: %s", res.status, res.body)
	}
	got := decode[gen.Session](t, res.body)
	if got.User.Id != fakeUser.ID || got.User.InstanceAdmin || got.CsrfToken == nil || *got.CsrfToken != goodCSRF {
		t.Errorf("body = %s", res.body)
	}
}

func TestUnauthenticatedRequestsAreRefused(t *testing.T) {
	c := loadContract(t)
	for name, tc := range map[string]struct {
		opts   server.Options
		cookie string
		status int
	}{
		"no cookie":       {server.Options{Auth: &fakeAuth{}}, "", http.StatusUnauthorized},
		"unknown session": {server.Options{Auth: &fakeAuth{}}, "forged", http.StatusUnauthorized},
		"no auth service": {server.Options{}, goodToken, http.StatusUnauthorized},
		"store down":      {server.Options{Auth: &fakeAuth{err: errors.New("pg down at 10.0.0.1")}}, goodToken, http.StatusServiceUnavailable},
		"empty cookie":    {server.Options{Auth: &fakeAuth{}}, "", http.StatusUnauthorized},
	} {
		req := get("/api/v1/auth/session")
		if tc.cookie != "" {
			req.AddCookie(&http.Cookie{Name: server.SessionCookie, Value: tc.cookie, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
		}
		res := c.do(t, server.New(tc.opts), req)
		if res.status != tc.status {
			t.Errorf("%s: status = %d, want %d", name, res.status, tc.status)
		}
		if tc.status == http.StatusUnauthorized && res.header.Get("WWW-Authenticate") == "" {
			t.Errorf("%s: 401 without WWW-Authenticate", name)
		}
		if strings.Contains(string(res.body), "10.0.0.1") {
			t.Errorf("%s: body shows the internal cause: %s", name, res.body)
		}
	}
}

func TestLogOutNeedsTheCSRFToken(t *testing.T) {
	c := loadContract(t)
	f := &fakeAuth{}
	h := server.New(server.Options{Auth: f})
	del := func(csrf string) response {
		return c.do(t, h, withSession(httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/api/v1/auth/session", nil), csrf))
	}
	for _, bad := range []string{"", "wrong", goodCSRF + "x"} {
		if res := del(bad); res.status != http.StatusForbidden {
			t.Errorf("CSRF %q: status = %d, want 403", bad, res.status)
		}
	}
	if len(f.loggedOut) != 0 {
		t.Fatalf("a request without the CSRF token logged out: %v", f.loggedOut)
	}
	res := del(goodCSRF)
	if res.status != http.StatusNoContent {
		t.Fatalf("status = %d: %s", res.status, res.body)
	}
	if ck := cookieOf(t, res.header); ck.Value != "" || ck.MaxAge >= 0 || !ck.HttpOnly {
		t.Errorf("cookie = %+v, want it cleared", ck)
	}
	if !slices.Equal(f.loggedOut, []string{goodToken}) {
		t.Errorf("logged out %v", f.loggedOut)
	}
	f.err = errors.New("down")
	if res := c.do(t, server.New(server.Options{Auth: &failingLogOut{f}}), withSession(httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/api/v1/auth/session", nil), goodCSRF)); res.status != http.StatusServiceUnavailable {
		t.Errorf("store down at logout: status = %d", res.status)
	}
}

// failingLogOut authenticates but fails to delete the session.
type failingLogOut struct{ *fakeAuth }

func (f *failingLogOut) Authenticate(ctx context.Context, token string) (identity.Principal, error) {
	g := *f.fakeAuth
	g.err = nil
	return g.Authenticate(ctx, token)
}

// TestRoutesMatchContract: the server's route table, which decides what
// each request needs, names exactly the spec's operations with their
// x-permission and whether they take a body.
func TestRoutesMatchContract(t *testing.T) {
	c := loadContract(t)
	routes := server.RouteActions()
	seen := 0
	for path, item := range c.doc.Paths.Map() {
		for method, op := range item.Operations() {
			pattern := method + " " + path
			rt, ok := routes[pattern]
			if !ok {
				t.Errorf("%s: no route entry", pattern)
				continue
			}
			seen++
			if perm, ok := op.Extensions["x-permission"].(string); !ok || string(rt.Action) != perm {
				t.Errorf("%s: route action %q, spec x-permission %q", pattern, rt.Action, perm)
			}
			if rt.JSONBody != (op.RequestBody != nil) {
				t.Errorf("%s: route jsonBody %v, spec has request body %v", pattern, rt.JSONBody, op.RequestBody != nil)
			}
		}
	}
	if seen != len(routes) {
		t.Errorf("route table has %d entries, spec %d operations", len(routes), seen)
	}
}

// TestEveryPermissionIsAnAction: identity.Authorize knows every permission
// the spec declares, so none is denied by accident of a typo.
func TestEveryPermissionIsAnAction(t *testing.T) {
	for p, rt := range server.RouteActions() {
		if !slices.Contains(identity.Actions(), rt.Action) {
			t.Errorf("%s: %q is not an identity action", p, rt.Action)
		}
	}
}

// TestEveryProtectedOperationRefusesAnonymous: every operation that is not
// public answers 401 without a session, whatever its handler does.
func TestEveryProtectedOperationRefusesAnonymous(t *testing.T) {
	c := loadContract(t)
	h := server.New(server.Options{Auth: &fakeAuth{open: true}})
	for p, rt := range server.RouteActions() {
		if rt.Action == identity.ActionPublic {
			continue
		}
		method, path, _ := strings.Cut(p, " ")
		res := c.do(t, h, jsonRequest(method, path, "{}"))
		if res.status != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", p, res.status)
		}
	}
}
