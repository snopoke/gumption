// Package config loads, validates and prints the configuration whose type,
// platform.Config, is part of the platform port: defaults, then settings
// from a file, the environment and flags, in that order of precedence
// (docs/configuration.md). The YAML file is parsed by the caller
// (cmd/gumption), because this module may import the standard library only.
package config

import (
	"fmt"
	"net"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/snopoke/gumption/internal/platform"
)

// Setting is one configuration value from a file, the environment or a
// flag, before it is parsed.
type Setting struct {
	Key    string // dotted path, e.g. server.listen
	Value  string // the value as written; parsed by the key's type
	Origin string // where it was set, for messages: "gumption.yaml:3", "$GUMPTION_SERVER_LISTEN", "--listen"
}

// OriginDefault is the origin of a key that nothing set.
const OriginDefault = "default"

// Effective is a loaded, valid configuration and where each key came from.
type Effective struct {
	Config  platform.Config
	origins map[string]string // key path -> origin; absent means the default
}

// Origin returns where key got its value: a Setting's Origin, or
// OriginDefault.
func (e *Effective) Origin(key string) string {
	if o, ok := e.origins[key]; ok {
		return o
	}
	return OriginDefault
}

// Problem is one reason a configuration is invalid.
type Problem struct {
	Key     string // dotted path
	Origin  string // where the bad value was set
	Message string // never contains the value of a secret key
}

func (p Problem) String() string {
	return p.Origin + ": " + p.Key + ": " + p.Message
}

// Error lists every problem found in a configuration, in the order
// the settings were given, then the validation problems.
type Error struct {
	Problems []Problem
}

func (e *Error) Error() string {
	lines := make([]string, 0, len(e.Problems)+1)
	lines = append(lines, "invalid configuration:")
	for _, p := range e.Problems {
		lines = append(lines, "  "+p.String())
	}
	return strings.Join(lines, "\n")
}

// Load starts from platform.DefaultConfig, applies settings in order (a later
// setting of the same key wins), and validates the result. Callers pass the
// file's settings, then EnvSettings, then flags, so the precedence is
// defaults < file < environment < flags. On any problem it returns a
// *Error listing all of them.
func Load(settings []Setting) (*Effective, error) {
	keys := platform.ConfigKeys()
	byPath := make(map[string]platform.ConfigKey, len(keys))
	for _, k := range keys {
		byPath[k.Path] = k
	}
	eff := &Effective{Config: platform.DefaultConfig(), origins: map[string]string{}}
	var problems []Problem
	for _, s := range settings {
		k, ok := byPath[s.Key]
		if !ok {
			problems = append(problems, Problem{Key: s.Key, Origin: s.Origin, Message: unknownKeyMessage(s.Key, keys)})
			continue
		}
		if err := setValue(k.Field(&eff.Config), s.Value); err != nil {
			problems = append(problems, Problem{Key: s.Key, Origin: s.Origin, Message: valueMessage(k, s.Value, err)})
			continue
		}
		eff.origins[s.Key] = s.Origin
	}
	for _, p := range validate(eff.Config) {
		p.Origin = eff.Origin(p.Key)
		problems = append(problems, p)
	}
	if len(problems) > 0 {
		return nil, &Error{Problems: problems}
	}
	return eff, nil
}

// EnvSettings returns a Setting for every configuration key whose
// environment variable is set to a non-empty value in environ (os.Environ
// form). An empty variable counts as unset. Other GUMPTION_* variables are
// ignored: some belong to commands rather than to the configuration (such
// as GUMPTION_CONFIG and GUMPTION_INGEST_KEY).
func EnvSettings(environ []string) []Setting {
	env := map[string]string{}
	for _, kv := range environ {
		name, value, ok := strings.Cut(kv, "=")
		if ok && strings.HasPrefix(name, platform.EnvPrefix) {
			env[name] = value
		}
	}
	var out []Setting
	for _, k := range platform.ConfigKeys() {
		if v := env[k.Env]; v != "" {
			out = append(out, Setting{Key: k.Path, Value: v, Origin: "$" + k.Env})
		}
	}
	return out
}

// unknownKeyMessage says a key does not exist: a section given a value, a
// value given keys, or else the closest key's name.
func unknownKeyMessage(key string, keys []platform.ConfigKey) string {
	var inSection []string
	for _, k := range keys {
		if strings.HasPrefix(k.Path, key+".") {
			inSection = append(inSection, k.Path)
		}
		if strings.HasPrefix(key, k.Path+".") {
			return k.Path + " is a value, not a section"
		}
	}
	if len(inSection) > 0 {
		return "is a section, not a value: set its keys (" + strings.Join(inSection, ", ") + ")"
	}
	best, bestDist := "", 3 // suggest only within two edits
	for _, k := range keys {
		if d := editDistance(key, k.Path); d < bestDist {
			best, bestDist = k.Path, d
		}
	}
	if best != "" {
		return fmt.Sprintf("unknown key (did you mean %s?)", best)
	}
	return "unknown key (see docs/configuration.md for every key)"
}

// valueMessage explains a value that does not parse, without echoing a
// secret.
func valueMessage(k platform.ConfigKey, value string, err error) string {
	if k.Secret {
		return "the value is not a valid " + k.Type + ": " + err.Error()
	}
	return fmt.Sprintf("%q is not a valid %s: %v", value, k.Type, err)
}

// setValue parses s into the leaf field v by the field's type.
func setValue(v reflect.Value, s string) error {
	switch p := v.Addr().Interface().(type) {
	case *string:
		*p = s
	case *bool:
		b, err := strconv.ParseBool(s)
		if err != nil {
			return fmt.Errorf("want true or false")
		}
		*p = b
	case *int:
		n, err := strconv.Atoi(s)
		if err != nil {
			return fmt.Errorf("want a whole number")
		}
		*p = n
	case *time.Duration:
		d, err := time.ParseDuration(s)
		if err != nil {
			return fmt.Errorf("want a duration such as 30s, 5m or 1h30m")
		}
		*p = d
	default:
		// platform.ConfigKeys rejects every other type, so this is unreachable.
		return fmt.Errorf("unsupported type %s", v.Type())
	}
	return nil
}

// validate checks the rules that a value of the right type can still break.
// Messages never contain a secret value. A new key with rules adds them here.
func validate(c platform.Config) []Problem {
	var out []Problem
	add := func(key, msg string) { out = append(out, Problem{Key: key, Message: msg}) }
	if msg := checkListen(c.Server.Listen); msg != "" {
		add("server.listen", msg)
	}
	if msg := checkDSN(c.Postgres.DSN, postgresDSN); msg != "" {
		add("postgres.dsn", msg)
	}
	if msg := checkDSN(c.ClickHouse.DSN, clickhouseDSN); msg != "" {
		add("clickhouse.dsn", msg)
	}
	return out
}

// checkListen requires host:port with a numeric port in 0-65535.
func checkListen(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Sprintf("%q is not a host:port address, such as :8080 or 127.0.0.1:8080", addr)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		return fmt.Sprintf("%q has an invalid port: want a number from 0 to 65535", addr)
	}
	return ""
}

// dsnRules says what a connection string may look like.
type dsnRules struct {
	schemes  []string
	keyValue bool // also accept key=value pairs (PostgreSQL)
	needHost bool // a URL must name a host (PostgreSQL may use a Unix socket: postgres:///db)
}

var (
	postgresDSN   = dsnRules{schemes: []string{"postgres", "postgresql"}, keyValue: true}
	clickhouseDSN = dsnRules{schemes: []string{"clickhouse", "tcp", "http", "https"}, needHost: true}
)

// urlPrefix matches a string that starts as a URL: a scheme, then "://".
var urlPrefix = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)

// checkDSN checks a connection string against rules. The DSN is secret, so
// the messages name at most its scheme.
func checkDSN(dsn string, rules dsnRules) string {
	want := "want a " + strings.Join(rules.schemes, "://, ") + ":// URL"
	if strings.TrimSpace(dsn) == "" {
		return "must not be empty"
	}
	if strings.ContainsAny(dsn, "\r\n") {
		return "contains a line break (a YAML block scalar? write it as a plain or quoted string)"
	}
	if !urlPrefix.MatchString(dsn) {
		if !rules.keyValue {
			return "is not a URL: " + want
		}
		// key=value form: pgx needs name=value pairs from the first field.
		if !strings.Contains(strings.Fields(dsn)[0], "=") {
			return "is neither a postgres:// URL nor key=value pairs (host=... dbname=...)"
		}
		return ""
	}
	u, err := url.Parse(dsn)
	if err != nil {
		return "is not a valid URL: " + want
	}
	// url.Parse lowercases the scheme, but the drivers match it exactly.
	if scheme, _, _ := strings.Cut(dsn, "://"); !slices.Contains(rules.schemes, scheme) {
		return fmt.Sprintf("has the scheme %q: %s", scheme, want)
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return "has an invalid port: want a number from 1 to 65535"
		}
	}
	if rules.needHost && u.Host == "" {
		return "has no host"
	}
	if u.User == nil && strings.Contains(dsn, "@") {
		return "has an @ but no user info before the host: percent-encode / ? # and @ in the user name, password and query"
	}
	return ""
}

// editDistance is the Levenshtein distance between a and b.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
