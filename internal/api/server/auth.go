package server

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/snopoke/gumption/internal/identity"
)

// SessionCookie is the name of the browser session cookie (api/openapi.yaml
// -> securitySchemes.sessionCookie).
const SessionCookie = "gumption_session"

// CSRFHeader carries the session's CSRF token on unsafe requests.
const CSRFHeader = "X-CSRF-Token"

// route is what the server needs to know about an operation before it runs:
// the permission it declares (x-permission) and whether it takes a JSON body.
type route struct {
	action   identity.Action
	jsonBody bool
}

// routes maps each operation's ServeMux pattern to its route. It mirrors
// api/openapi.yaml; TestRoutesMatchContract fails when they differ, so a new
// operation cannot be served without a declared permission.
var routes = map[string]route{
	"GET /healthz":                {action: identity.ActionPublic},
	"GET /readyz":                 {action: identity.ActionPublic},
	"GET /api/v1/auth/setup":      {action: identity.ActionPublic},
	"POST /api/v1/auth/signup":    {action: identity.ActionPublic, jsonBody: true},
	"POST /api/v1/auth/login":     {action: identity.ActionPublic, jsonBody: true},
	"GET /api/v1/auth/session":    {action: identity.ActionSessionRead},
	"DELETE /api/v1/auth/session": {action: identity.ActionSessionDelete},
}

type principalKey struct{}

// principalFrom returns the principal the request was authenticated as.
func principalFrom(ctx context.Context) identity.Principal {
	p, ok := ctx.Value(principalKey{}).(identity.Principal)
	if !ok {
		return identity.Principal{}
	}
	return p
}

// sessionTokenKey holds the session cookie's value, for logout.
type sessionTokenKey struct{}

func sessionTokenFrom(ctx context.Context) string {
	t, ok := ctx.Value(sessionTokenKey{}).(string)
	if !ok {
		return ""
	}
	return t
}

// authenticate runs before the generated handlers (and so before a body is
// decoded). For the operation the request matches, it refuses a JSON
// operation's body that is not application/json (so a cross-site form cannot
// send it without a CORS preflight), then, unless the operation is public,
// authenticates the session cookie, checks the CSRF header on unsafe
// methods, and calls identity.Authorize, the only authorisation check.
// Requests that match no operation pass through to the not-found handling.
func authenticate(mux *http.ServeMux, auth identity.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pattern := mux.Handler(r)
		if pattern == "" {
			mux.ServeHTTP(w, r)
			return
		}
		rt, ok := routes[pattern]
		if !ok {
			// A served operation with no route entry: refuse rather than
			// serve it unchecked (TestRoutesMatchContract prevents this).
			writeProblem(w, http.StatusInternalServerError, "")
			return
		}
		if rt.jsonBody && !isJSON(r.Header.Get("Content-Type")) {
			writeProblem(w, http.StatusUnsupportedMediaType, "the body must be application/json")
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), secureKey{}, secureRequest(r)))
		if rt.action == identity.ActionPublic {
			mux.ServeHTTP(w, r)
			return
		}
		p, token, err := authorize(r, auth, rt.action)
		if err != nil {
			writeAuthError(w, err)
			return
		}
		mux.ServeHTTP(w, withPrincipal(r, p, token))
	})
}

// withPrincipal returns r with its principal and session token in its context.
func withPrincipal(r *http.Request, p identity.Principal, token string) *http.Request {
	ctx := context.WithValue(r.Context(), principalKey{}, p)
	return r.WithContext(context.WithValue(ctx, sessionTokenKey{}, token))
}

// authorize returns the request's principal and session token, or the error
// that refuses it.
func authorize(r *http.Request, auth identity.Service, action identity.Action) (identity.Principal, string, error) {
	var p identity.Principal
	var token string
	if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" && auth != nil {
		p, err = auth.Authenticate(r.Context(), c.Value)
		if err != nil && !errors.Is(err, identity.ErrUnauthenticated) {
			return identity.Principal{}, "", err
		}
		token = c.Value
	}
	if err := identity.Authorize(p, action, uuid.Nil); err != nil {
		return identity.Principal{}, "", err
	}
	if !safeMethod(r.Method) {
		if err := p.CheckCSRF(r.Header.Get(CSRFHeader)); err != nil {
			return identity.Principal{}, "", err
		}
	}
	return p, token, nil
}

// writeAuthError answers a refused request. Causes other than the identity
// module's own errors (a store that is down) are not shown.
func writeAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		w.Header().Set("WWW-Authenticate", `Bearer realm="gumption"`)
		writeProblem(w, http.StatusUnauthorized, "log in, or send a personal API token")
	case errors.Is(err, identity.ErrForbidden):
		writeProblem(w, http.StatusForbidden, err.Error())
	default:
		writeProblem(w, http.StatusServiceUnavailable, "the user store is unavailable")
	}
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

func isJSON(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && mt == "application/json"
}

// secureKey holds whether the request came over HTTPS (secureRequest).
type secureKey struct{}

// secureRequest reports whether r came over HTTPS, directly or through a
// proxy that says so. Trusting the header only ever adds the Secure flag.
func secureRequest(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

// sessionCookie returns the Set-Cookie value for a session token that
// expires at expires; an empty token clears the cookie. The cookie is
// HTTP-only (scripts cannot read it), SameSite=Lax (other sites' requests do
// not carry it, except top-level navigations), and Secure when the request
// came over HTTPS.
func sessionCookie(ctx context.Context, token string, expires time.Time) string {
	secure, ok := ctx.Value(secureKey{}).(bool)
	//nolint:gosec // G124: Secure is set whenever the request came over HTTPS; an install served over plain HTTP still needs its session cookie
	c := &http.Cookie{
		Name:     SessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   ok && secure,
	}
	if token == "" {
		c.MaxAge = -1
	} else {
		c.Expires = expires
		c.MaxAge = max(1, int(time.Until(expires).Seconds()))
	}
	return c.String()
}
