package config

import (
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/snopoke/gumption/internal/platform"
)

// Redacted replaces the hidden parts of a secret value.
const Redacted = "REDACTED"

// Redact hides a secret value for printing. A URL keeps its scheme,
// host, path and harmless query parameters, so an operator can still see
// where it points; its password and any query parameter whose name
// suggests a secret are replaced by Redacted. Anything else is replaced as
// a whole. An empty value stays empty, so an unset secret is visible.
func Redact(v string) string {
	if v == "" {
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme == "" || u.Host == "" || u.Opaque != "" {
		return Redacted
	}
	// An unescaped / ? or # in a password ends the authority early, so
	// "postgres://u:12/secret@db/x" parses with no user and the password in
	// the path. An "@" outside the user info means the parse cannot be
	// trusted to have found the password.
	if u.User == nil && strings.Contains(v, "@") {
		return Redacted
	}
	if _, has := u.User.Password(); has {
		u.User = url.UserPassword(u.User.Username(), Redacted)
	}
	if u.RawQuery != "" {
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return Redacted
		}
		for name := range q {
			if secretParam(name) {
				q[name] = []string{Redacted}
			}
		}
		u.RawQuery = q.Encode()
	}
	u.Fragment, u.RawFragment = "", ""
	// url.URL.String escapes the placeholder's characters as needed, and
	// Redacted needs none, so the output reads as written.
	return u.String()
}

// secretParam reports whether a query parameter's name suggests a secret.
func secretParam(name string) bool {
	n := strings.ToLower(name)
	for _, s := range []string{"pass", "secret", "token", "key", "auth", "cred", "jwt", "sslcert", "sslpassword"} {
		if strings.Contains(n, s) {
			return true
		}
	}
	return false
}

// Value is one key of an effective configuration, ready to print.
type Value struct {
	Key    platform.ConfigKey
	Value  string // secret values redacted
	Origin string
}

// Values lists every key with its value (secrets redacted) and origin, in
// declaration order.
func (e *Effective) Values() []Value {
	keys := platform.ConfigKeys()
	out := make([]Value, 0, len(keys))
	for _, k := range keys {
		v := k.Format(&e.Config)
		if k.Secret {
			v = Redact(v)
		}
		out = append(out, Value{Key: k, Value: v, Origin: e.Origin(k.Path)})
	}
	return out
}

// WriteYAML prints the effective configuration as a YAML file, secrets
// redacted, with each key's origin in a comment. Without the secrets, the
// output loads back as the same configuration.
func (e *Effective) WriteYAML(w io.Writer) error {
	var b strings.Builder
	b.WriteString("# Effective configuration. Secrets are " + Redacted + "; each comment says where the value came from.\n")
	var section []string
	for _, v := range e.Values() {
		parts := strings.Split(v.Key.Path, ".")
		parent, name := parts[:len(parts)-1], parts[len(parts)-1]
		common := 0
		for common < len(section) && common < len(parent) && section[common] == parent[common] {
			common++
		}
		for i := common; i < len(parent); i++ {
			fmt.Fprintf(&b, "%s%s:\n", strings.Repeat("  ", i), parent[i])
		}
		section = parent
		fmt.Fprintf(&b, "%s%s: %s # %s\n", strings.Repeat("  ", len(parent)), name, yamlScalar(v.Key.Type, v.Value), v.Origin)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// yamlScalar writes a value so YAML reads it back as the same string, bool
// or number. Go's double-quoted escapes are all valid YAML escapes.
func yamlScalar(typ, v string) string {
	if typ == "bool" || typ == "integer" {
		return v
	}
	return strconv.Quote(v)
}
