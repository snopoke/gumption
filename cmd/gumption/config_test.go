package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/snopoke/gumption/internal/platform"
	"github.com/snopoke/gumption/internal/platform/config"
)

// writeConfig writes a configuration file in a test directory.
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gumption.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// validate runs `gumption config validate` with args.
func validate(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(append([]string{"config", "validate"}, args...), &out, &errOut)
	return code, out.String(), errOut.String()
}

// clearConfigEnv unsets every configuration variable for the test, so the
// developer's environment cannot change the result.
func clearConfigEnv(t *testing.T) {
	t.Helper()
	t.Setenv(platform.ConfigFileEnv, "")
	for _, k := range platform.ConfigKeys() {
		t.Setenv(k.Env, "")
	}
}

func TestConfigValidatePrintsEffectiveConfig(t *testing.T) {
	clearConfigEnv(t)
	path := writeConfig(t, `# Gumption
server:
  listen: "127.0.0.1:9090"
postgres:
  dsn: postgres://gumption:file-secret@db:5432/gumption?sslmode=require
clickhouse:
  dsn: clickhouse://gumption:file-secret@ch:9000/gumption
`)
	t.Setenv("GUMPTION_CLICKHOUSE_DSN", "clickhouse://gumption:env-secret@ch2:9000/gumption")
	code, stdout, stderr := validate(t, "--config", path)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	for _, want := range []string{
		`listen: "127.0.0.1:9090" # ` + path + `:3`,
		`dsn: "postgres://gumption:REDACTED@db:5432/gumption?sslmode=require" # ` + path + `:5`,
		`dsn: "clickhouse://gumption:REDACTED@ch2:9000/gumption" # $GUMPTION_CLICKHOUSE_DSN`,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "secret") || stderr != "" {
		t.Errorf("stdout shows a secret or stderr is not empty:\n%s\nstderr %q", stdout, stderr)
	}

	// The output is itself a valid configuration file that loads back to the
	// same non-secret values.
	again, problems, err := yamlSettings([]byte(stdout), "out.yaml")
	if err != nil || len(problems) > 0 {
		t.Fatal(err, problems)
	}
	eff, err := config.Load(again)
	if err != nil {
		t.Fatal(err)
	}
	if eff.Config.Server.Listen != "127.0.0.1:9090" {
		t.Errorf("round trip: listen = %q", eff.Config.Server.Listen)
	}
}

func TestConfigValidateFileFromEnvironment(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv(platform.ConfigFileEnv, writeConfig(t, "server:\n  listen: ':7070'\n"))
	code, stdout, stderr := validate(t)
	if code != 0 || !strings.Contains(stdout, `listen: ":7070"`) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestConfigValidateWithoutFileUsesDefaults(t *testing.T) {
	clearConfigEnv(t)
	code, stdout, stderr := validate(t)
	if code != 0 || !strings.Contains(stdout, `listen: ":8080" # default`) || strings.Contains(stdout, "gumption:gumption@") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// aliasBomb returns a YAML file whose aliases would expand to width^depth
// nodes if they were followed ("billion laughs").
func aliasBomb(depth, width int) string {
	var b strings.Builder
	b.WriteString("l0: &l0 x\n")
	for d := 1; d <= depth; d++ {
		fmt.Fprintf(&b, "l%d: &l%d [", d, d)
		for w := range width {
			if w > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "*l%d", d-1)
		}
		b.WriteString("]\n")
	}
	fmt.Fprintf(&b, "server: *l%d\n", depth)
	return b.String()
}

func TestConfigValidateRejectsInvalidFiles(t *testing.T) {
	tests := []struct{ name, file, want string }{
		{"unknown key", "server:\n  listn: ':80'\n", ":2: server.listn: unknown key (did you mean server.listen?)"},
		{"bad value", "server:\n  listen: nope\n", `:2: server.listen: "nope" is not a host:port address`},
		{"bad secret", "postgres:\n  dsn: 'mysql://u:file-secret@db/x'\n", `:2: postgres.dsn: has the scheme "mysql"`},
		{"syntax error", "server:\n  listen: [':80'\n", "gumption.yaml: yaml: line "},
		{"list", "server:\n  listen:\n    - ':80'\n", ":3: server.listen: lists are not supported"},
		{"duplicate key", "server:\n  listen: ':80'\n  listen: ':81'\n", ":3: server.listen is written twice (first on line 2)"},
		{"duplicate section", "server:\n  listen: ':80'\nserver:\n  listen: ':81'\n", ":3: server is written twice (first on line 1)"},
		{"top-level list", "- server\n", ":1: the top level must be a mapping"},
		{"two documents", "server: {}\n---\nserver: {}\n", "holds one YAML document"},
		{"merge key", "base: &b {listen: ':80'}\nserver:\n  <<: *b\n", ":3: keys must be plain names"},
		{"section as value", "server: ':80'\n", ":1: server: is a section, not a value"},
		{"self-referencing alias", "a: &a {b: *a}\n", ":1: b: an alias (*name) may only repeat a single value"},
		{"alias bomb", aliasBomb(8, 10), "an alias (*name) may only repeat a single value"},
		{"empty mapping at a value", "server:\n  listen: {}\n", ":2: server.listen is a value, not a section"},
		{"empty mapping at a secret", "postgres:\n  dsn: {}\n", ":2: postgres.dsn is a value, not a section"},
		{"empty unknown section", "sever: {}\n", ":1: sever: unknown key or section"},
		{"null unknown section", "sever:\n", ":1: sever: unknown key or section"},
		{"null unknown key", "server:\n  listn:\n", ":2: server.listn: unknown key or section"},
		{"tilde unknown key", "postgres:\n  dns: ~\n", ":2: postgres.dns: unknown key or section"},
		{"null under a value", "server:\n  listen:\n    port:\n", ":3: server.listen.port: server.listen is a value, not a section"},
		{"block scalar DSN", "postgres:\n  dsn: |\n    postgres://u:file-secret@db/x\n", "contains a line break"},
		{"dotted key", "\"server.listen\": ':81'\n", ":1: keys must be plain names without dots"},
		{"secret with an unescaped slash", "postgres:\n  dsn: 'postgres://u:12/file-secret@db/x'\n", "has an @ but no user info"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearConfigEnv(t)
			code, stdout, stderr := validate(t, "--config", writeConfig(t, tt.file))
			if code != 1 {
				t.Errorf("exit code = %d, want 1", code)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want nothing printed", stdout)
			}
			if !strings.Contains(stderr, tt.want) || !strings.HasPrefix(stderr, "gumption config validate: ") {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tt.want)
			}
			if strings.Contains(stderr, "file-secret") {
				t.Errorf("stderr shows a secret: %q", stderr)
			}
		})
	}
}

// Structural problems in the file do not hide the value problems of the
// same run: both are reported at once.
func TestConfigValidateReportsFileAndValueProblemsTogether(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("GUMPTION_CLICKHOUSE_DSN", "mysql://ch/x")
	file := "server:\n  listen: nope\npostgres:\n  dsn: [x]\n  dsn: y\n"
	code, _, stderr := validate(t, "--config", writeConfig(t, file))
	for _, want := range []string{
		":4: postgres.dsn: lists are not supported",
		":5: postgres.dsn is written twice (first on line 4)",
		`:2: server.listen: "nope" is not a host:port address`,
		`$GUMPTION_CLICKHOUSE_DSN: clickhouse.dsn: has the scheme "mysql"`,
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", stderr, want)
		}
	}
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
}

func TestConfigValidateRejectsLargeFiles(t *testing.T) {
	clearConfigEnv(t)
	big := "# " + strings.Repeat("x", maxConfigSize) + "\n"
	code, _, stderr := validate(t, "--config", writeConfig(t, big))
	if code != 1 || !strings.Contains(stderr, "larger than 1 MiB") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestAliasedKeysReportTheirOwnLine(t *testing.T) {
	_, problems, err := yamlSettings([]byte("server:\n  &k listen: ':80'\n  *k : ':81'\n"), "g.yaml")
	if err != nil || len(problems) != 1 || !strings.HasPrefix(problems[0], "g.yaml:3: server.listen is written twice (first on line 2)") {
		t.Errorf("problems = %q, err %v", problems, err)
	}
}

func TestConfigValidateMissingFile(t *testing.T) {
	clearConfigEnv(t)
	code, _, stderr := validate(t, "--config", filepath.Join(t.TempDir(), "absent.yaml"))
	if code != 1 || !strings.Contains(stderr, "configuration file: open ") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestConfigCommandUsage(t *testing.T) {
	tests := []struct {
		args       []string
		wantCode   int
		wantOutput string
	}{
		{[]string{"config"}, 2, "gumption config validate"},
		{[]string{"config", "help"}, 0, "gumption config validate"},
		{[]string{"config", "lint"}, 2, `unknown subcommand "lint"`},
		{[]string{"config", "validate", "extra"}, 2, `unexpected argument "extra"`},
		{[]string{"config", "validate", "--nope"}, 2, "flag provided but not defined"},
		{[]string{"config", "validate", "-h"}, 0, "-config path"},
	}
	for _, tt := range tests {
		var stdout, stderr bytes.Buffer
		code := run(tt.args, &stdout, &stderr)
		if code != tt.wantCode || !strings.Contains(stdout.String()+stderr.String(), tt.wantOutput) {
			t.Errorf("%v: exit %d, output %q; want exit %d and %q", tt.args, code, stdout.String()+stderr.String(), tt.wantCode, tt.wantOutput)
		}
	}
	if !strings.Contains(usage, "config") {
		t.Error("usage does not list config")
	}
}

func TestYAMLSettings(t *testing.T) {
	got, problems, err := yamlSettings([]byte(`
defaults: &listen "0.0.0.0:80"
server:
  listen: *listen
postgres:
  dsn:            # no value: keeps the default
clickhouse: {dsn: "clickhouse://ch/x"}
`), "g.yaml")
	if err != nil || len(problems) > 0 {
		t.Fatal(err, problems)
	}
	want := []config.Setting{
		{Key: "defaults", Value: "0.0.0.0:80", Origin: "g.yaml:2"},
		{Key: "server.listen", Value: "0.0.0.0:80", Origin: "g.yaml:4"}, // the alias's own line
		{Key: "clickhouse.dsn", Value: "clickhouse://ch/x", Origin: "g.yaml:7"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("settings = %+v\nwant %+v", got, want)
	}
	for _, empty := range []string{"", "# only a comment\n", "~\n", "server: {}\n", "server:\n", "server:\n  listen: ~\n"} {
		if got, _, err := yamlSettings([]byte(empty), "g.yaml"); err != nil || len(got) != 0 {
			t.Errorf("%q: settings %v, err %v; want none", empty, got, err)
		}
	}
}

func TestFlagsOverrideEnvironmentAndFile(t *testing.T) {
	clearConfigEnv(t)
	path := writeConfig(t, "server:\n  listen: ':7000'\n")
	t.Setenv("GUMPTION_SERVER_LISTEN", ":7001")
	eff, err := loadConfig(path, os.Environ(), []config.Setting{{Key: "server.listen", Value: ":7002", Origin: "--listen"}})
	if err != nil {
		t.Fatal(err)
	}
	if eff.Config.Server.Listen != ":7002" || eff.Origin("server.listen") != "--listen" {
		t.Errorf("listen = %q from %q, want :7002 from --listen", eff.Config.Server.Listen, eff.Origin("server.listen"))
	}
	eff, err = loadConfig(path, os.Environ(), nil)
	if err != nil || eff.Config.Server.Listen != ":7001" {
		t.Errorf("without the flag: %v, %v; want :7001 from the environment", eff, err)
	}
}

func TestEnvValueTakesTheLast(t *testing.T) {
	if got := envValue([]string{"A=1", "B=2", "A=3", "C"}, "A"); got != "3" {
		t.Errorf("envValue = %q, want 3", got)
	}
}
