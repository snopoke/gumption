//go:build integration

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/snopoke/gumption/internal/api/server"
	"github.com/snopoke/gumption/internal/metastore/postgres"
	"github.com/snopoke/gumption/internal/metastore/postgres/pgtest"
	"github.com/snopoke/gumption/schema"
	"github.com/snopoke/gumption/web"
)

const testPassword = "correct horse battery"

// authClient is a browser-like client: it keeps cookies and sends JSON.
type authClient struct {
	t      *testing.T
	base   string
	c      *http.Client
	csrf   string
	cookie string // sent as the session cookie when set (a replay)
}

type reply struct {
	status    int
	setCookie string
	body      map[string]any
}

func (a *authClient) do(method, path, body string) reply {
	a.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, a.base+path, r)
	if err != nil {
		a.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.csrf != "" {
		req.Header.Set(server.CSRFHeader, a.csrf)
	}
	if a.cookie != "" {
		req.Header.Set("Cookie", server.SessionCookie+"="+a.cookie)
	}
	res, err := a.c.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	b, err := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		a.t.Fatal(err)
	}
	out := reply{status: res.StatusCode, setCookie: res.Header.Get("Set-Cookie")}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &out.body); err != nil {
			a.t.Fatalf("%s %s: %v: %s", method, path, err, b)
		}
	}
	return out
}

func (a *authClient) want(method, path, body string, status int) reply {
	a.t.Helper()
	r := a.do(method, path, body)
	if r.status != status {
		a.t.Fatalf("%s %s: status %d, want %d: %v", method, path, r.status, status, r.body)
	}
	return r
}

func newAuthClient(t *testing.T, base string) *authClient {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &authClient{t: t, base: base, c: &http.Client{Jar: jar}}
}

// startAuthServer serves what `gumption serve` builds on a migrated
// PostgreSQL database.
func startAuthServer(t *testing.T) (string, *pgxpool.Pool) {
	t.Helper()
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
	pool, err := postgres.Open(ctx, pg.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err = postgres.Migrate(ctx, pool, schema.Postgres()); err != nil {
		t.Fatal(err)
	}
	opts, err := serverOptions(pool)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(routes(server.New(opts), web.Handler()))
	t.Cleanup(srv.Close)
	return srv.URL, pool
}

// TestBootstrapAuth runs the m1-008 flow against the server serve builds:
// the first user signs up and is instance admin, sign-up then closes, the
// session cookie authenticates, logout needs the CSRF token and kills the
// session server-side, and login starts a new session.
func TestBootstrapAuth(t *testing.T) {
	base, pool := startAuthServer(t)
	ada := newAuthClient(t, base)
	if r := ada.want("GET", "/api/v1/auth/setup", "", 200); r.body["signup_open"] != true {
		t.Fatalf("setup = %v, want sign-up open on a new install", r.body)
	}
	ada.want("GET", "/api/v1/auth/session", "", 401)
	r := ada.want("POST", "/api/v1/auth/signup", `{"email":"Ada@Example.com","name":"Ada","password":"`+testPassword+`"}`, 201)
	for _, attr := range []string{server.SessionCookie + "=", "HttpOnly", "SameSite=Lax", "Path=/"} {
		if !strings.Contains(r.setCookie, attr) {
			t.Errorf("Set-Cookie %q lacks %s", r.setCookie, attr)
		}
	}
	cookie := strings.TrimPrefix(strings.SplitN(r.setCookie, ";", 2)[0], server.SessionCookie+"=")
	if user, ok := r.body["user"].(map[string]any); !ok || user["instance_admin"] != true || user["email"] != "ada@example.com" {
		t.Errorf("first user = %v, want the instance admin", r.body["user"])
	}
	checkStoredHashes(t, pool, cookie)

	csrf, ok := ada.want("GET", "/api/v1/auth/session", "", 200).body["csrf_token"].(string)
	if !ok || csrf == "" {
		t.Fatal("the session has no CSRF token")
	}
	if r := ada.want("GET", "/api/v1/auth/setup", "", 200); r.body["signup_open"] != false {
		t.Errorf("setup after sign-up = %v, want closed", r.body)
	}
	bob := newAuthClient(t, base)
	bob.want("POST", "/api/v1/auth/signup", `{"email":"bob@example.com","name":"Bob","password":"`+testPassword+`"}`, 403)
	bob.want("GET", "/api/v1/auth/session", "", 401)
	bob.want("POST", "/api/v1/auth/login", `{"email":"ada@example.com","password":"wrong password"}`, 401)

	ada.want("DELETE", "/api/v1/auth/session", "", 403) // no CSRF header
	ada.csrf = csrf
	ada.want("DELETE", "/api/v1/auth/session", "", 204)
	ada.csrf = ""
	ada.want("GET", "/api/v1/auth/session", "", 401)
	replay := newAuthClient(t, base)
	replay.cookie = cookie
	replay.want("GET", "/api/v1/auth/session", "", 401) // dead server-side, not only cleared in the jar

	ada.want("POST", "/api/v1/auth/login", `{"email":"ada@example.com","password":"`+testPassword+`"}`, 200)
	ada.want("GET", "/api/v1/auth/session", "", 200)
}

// checkStoredHashes: the database holds an argon2id hash of the password
// and the SHA-256 of the session token, never the secrets.
func checkStoredHashes(t *testing.T, pool *pgxpool.Pool, cookie string) {
	t.Helper()
	var hash string
	if err := pool.QueryRow(t.Context(), "SELECT password_hash FROM users").Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") || strings.Contains(hash, testPassword) {
		t.Errorf("stored password hash = %q, want argon2id", hash)
	}
	var stored []byte
	if err := pool.QueryRow(t.Context(), "SELECT token_hash FROM sessions").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if len(stored) != 32 || strings.Contains(string(stored), cookie) {
		t.Errorf("stored token hash %x, want SHA-256 of the cookie only", stored)
	}
}
