package config

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/snopoke/gumption/internal/platform"
)

func TestLoadConfigDefaults(t *testing.T) {
	eff, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if eff.Config != platform.DefaultConfig() {
		t.Errorf("config = %+v, want the defaults", eff.Config)
	}
	if o := eff.Origin("server.listen"); o != OriginDefault {
		t.Errorf("origin = %q, want %q", o, OriginDefault)
	}
}

// Precedence is defaults < file < environment < flags: callers pass the
// layers in that order, and the last setting of a key wins.
func TestLoadConfigPrecedence(t *testing.T) {
	file := []Setting{
		{Key: "server.listen", Value: ":7000", Origin: "g.yaml:2"},
		{Key: "postgres.dsn", Value: "postgres://file@db/x", Origin: "g.yaml:4"},
		{Key: "clickhouse.dsn", Value: "clickhouse://file@ch/x", Origin: "g.yaml:6"},
	}
	env := EnvSettings([]string{
		"GUMPTION_POSTGRES_DSN=postgres://env@db/x",
		"GUMPTION_CLICKHOUSE_DSN=clickhouse://env@ch/x",
		"GUMPTION_INGEST_KEY=not-a-config-key",
		"PATH=/bin",
	})
	flags := []Setting{{Key: "clickhouse.dsn", Value: "clickhouse://flag@ch/x", Origin: "--clickhouse"}}

	eff, err := Load(append(append(file, env...), flags...))
	if err != nil {
		t.Fatal(err)
	}
	want := platform.Config{
		Server:     platform.ServerConfig{Listen: ":7000"},
		Postgres:   platform.PostgresConfig{DSN: "postgres://env@db/x"},
		ClickHouse: platform.ClickHouseConfig{DSN: "clickhouse://flag@ch/x"},
	}
	if eff.Config != want {
		t.Errorf("config = %+v, want %+v", eff.Config, want)
	}
	for key, origin := range map[string]string{
		"server.listen":  "g.yaml:2",
		"postgres.dsn":   "$GUMPTION_POSTGRES_DSN",
		"clickhouse.dsn": "--clickhouse",
	} {
		if got := eff.Origin(key); got != origin {
			t.Errorf("origin of %s = %q, want %q", key, got, origin)
		}
	}

	// Each layer alone overrides the defaults.
	for name, layer := range map[string][]Setting{"file": file, "env": env, "flags": flags} {
		eff, err := Load(layer)
		if err != nil {
			t.Fatal(name, err)
		}
		if eff.Config == platform.DefaultConfig() {
			t.Errorf("%s: the defaults were not overridden", name)
		}
	}
}

func TestEnvSettingsIgnoresEmptyAndUnknown(t *testing.T) {
	got := EnvSettings([]string{
		"GUMPTION_SERVER_LISTEN=",
		"GUMPTION_CONFIG=/etc/gumption.yaml",
		"GUMPTION_NOT_A_KEY=1",
		"gumption_postgres_dsn=postgres://lower@db/x",
		"GUMPTION_CLICKHOUSE_DSN=clickhouse://a=b@ch/x",
		"MALFORMED",
	})
	want := []Setting{{Key: "clickhouse.dsn", Value: "clickhouse://a=b@ch/x", Origin: "$GUMPTION_CLICKHOUSE_DSN"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("settings = %+v, want %+v", got, want)
	}
}

func TestLoadConfigReportsEveryProblem(t *testing.T) {
	_, err := Load([]Setting{
		{Key: "server.lisen", Value: "x", Origin: "g.yaml:2"},
		{Key: "server", Value: ":80", Origin: "g.yaml:1"},
		{Key: "server.listen.port", Value: "80", Origin: "g.yaml:5"},
		{Key: "nothing.like.it", Value: "x", Origin: "g.yaml:9"},
		{Key: "server.listen", Value: "localhost", Origin: "$GUMPTION_SERVER_LISTEN"},
		{Key: "postgres.dsn", Value: "mysql://u:hunter2@db/x", Origin: "--postgres"}, //nolint:gosec // G101: a fake password the test checks is never shown
		{Key: "clickhouse.dsn", Value: "", Origin: "g.yaml:7"},
	})
	var ce *Error
	if !errors.As(err, &ce) {
		t.Fatalf("err = %v, want a *Error", err)
	}
	want := []string{
		"g.yaml:2: server.lisen: unknown key (did you mean server.listen?)",
		"g.yaml:1: server: is a section, not a value: set its keys (server.listen)",
		"g.yaml:5: server.listen.port: server.listen is a value, not a section",
		"g.yaml:9: nothing.like.it: unknown key (see docs/configuration.md for every key)",
		`$GUMPTION_SERVER_LISTEN: server.listen: "localhost" is not a host:port address, such as :8080 or 127.0.0.1:8080`,
		`--postgres: postgres.dsn: has the scheme "mysql": want a postgres://, postgresql:// URL`,
		"g.yaml:7: clickhouse.dsn: must not be empty",
	}
	var got []string
	for _, p := range ce.Problems {
		got = append(got, p.String())
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("the error shows a secret: %v", err)
	}
	if !strings.HasPrefix(err.Error(), "invalid configuration:\n  g.yaml:2: ") {
		t.Errorf("Error() = %q", err.Error())
	}
}

func TestValidation(t *testing.T) {
	tests := []struct {
		key, value, want string // want "" means valid
	}{
		{"server.listen", ":8080", ""},
		{"server.listen", "127.0.0.1:0", ""},
		{"server.listen", "[::1]:443", ""},
		{"server.listen", ":65536", "invalid port"},
		{"server.listen", ":http", "invalid port"},
		{"server.listen", ":-1", "invalid port"},
		{"postgres.dsn", "postgres://u:p@db:5432/x?sslmode=require", ""},
		{"postgres.dsn", "postgresql://db/x", ""},
		{"postgres.dsn", "host=db user=u password=p dbname=x", ""},
		{"postgres.dsn", "   ", "must not be empty"},
		{"postgres.dsn", "postgres:///x", ""},
		{"postgres.dsn", "postgres:///gumption?host=/var/run/postgresql", ""},
		{"postgres.dsn", "gumption:hunter2@db:5432/x", "is neither a postgres:// URL nor key=value pairs"},
		{"postgres.dsn", "host=db password=a://b", ""},
		{"clickhouse.dsn", "clickhouse:///x", "has no host"},
		{"postgres.dsn", "POSTGRES://u:hunter2@db/x", `has the scheme "POSTGRES"`},
		{"postgres.dsn", "postgres://u:hunter2@db:99999/x", "has an invalid port"},
		{"postgres.dsn", "postgres://u:hunter2@h1:5432,h2:5433/x", ""},
		{"postgres.dsn", "postgres://u:hunter2@db/x\n", "contains a line break"},
		{"postgres.dsn", "postgres://u:p@db/%zz", "is not a valid URL"},
		{"clickhouse.dsn", "clickhouse://u:p@ch:9000/x", ""},
		{"clickhouse.dsn", "https://ch:8443/x", ""},
		{"clickhouse.dsn", "host=ch", "is not a URL"},
		{"postgres.dsn", "postgres://u:12/secret@db/x", "has an @ but no user info"},
		{"clickhouse.dsn", "clickhouse://u:12?secret@ch/x", "has an @ but no user info"},
		{"postgres.dsn", "postgres://u:p%2Fs@db/x?options=a@b", ""},
	}
	for _, tt := range tests {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			_, err := Load([]Setting{{Key: tt.key, Value: tt.value, Origin: "test"}})
			switch {
			case tt.want == "" && err != nil:
				t.Errorf("err = %v, want valid", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Errorf("err = %v, want it to contain %q", err, tt.want)
			case err != nil && strings.Contains(err.Error(), "hunter2"):
				t.Errorf("err shows the secret: %v", err)
			}
		})
	}
}

// The supported leaf types parse and report errors by type; secret keys
// never echo the value.
func TestSetValueTypes(t *testing.T) {
	var s struct {
		S string
		B bool
		N int
		D time.Duration
		F float64
	}
	v := reflect.ValueOf(&s).Elem()
	for i, in := range []string{"text", "true", "42", "1h30m"} {
		if err := setValue(v.Field(i), in); err != nil {
			t.Errorf("field %d: %v", i, err)
		}
	}
	if s.S != "text" || !s.B || s.N != 42 || s.D != 90*time.Minute {
		t.Errorf("parsed = %+v", s)
	}
	for i, in := range []string{"", "yes", "4.2", "90"} {
		if i == 0 {
			continue // every string is a valid string
		}
		if err := setValue(v.Field(i), in); err == nil {
			t.Errorf("field %d accepted %q", i, in)
		}
	}
	if err := setValue(v.Field(4), "1.5"); err == nil {
		t.Error("an unsupported type was accepted")
	}

	plain := platform.ConfigKey{Path: "x.n", Type: "integer"}
	if msg := valueMessage(plain, "4.2", errors.New("want a whole number")); msg != `"4.2" is not a valid integer: want a whole number` {
		t.Errorf("message = %q", msg)
	}
	secret := platform.ConfigKey{Path: "x.s", Type: "integer", Secret: true}
	if msg := valueMessage(secret, "hunter2", errors.New("want a whole number")); strings.Contains(msg, "hunter2") {
		t.Errorf("message shows the secret: %q", msg)
	}
}

func TestEditDistance(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want int
	}{{"", "", 0}, {"abc", "", 3}, {"server.lisen", "server.listen", 1}, {"kitten", "sitting", 3}} {
		if got := editDistance(tt.a, tt.b); got != tt.want {
			t.Errorf("editDistance(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}
