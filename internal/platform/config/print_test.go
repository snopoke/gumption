package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/snopoke/gumption/internal/platform"
)

func TestRedact(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"postgres://gumption:hunter2@db:5432/gumption?sslmode=disable",
			"postgres://gumption:REDACTED@db:5432/gumption?sslmode=disable"},
		{"postgres://gumption@db/x", "postgres://gumption@db/x"},
		{"postgres://db/x?password=hunter2&sslmode=require&sslkey=/k&application_name=g",
			"postgres://db/x?application_name=g&password=REDACTED&sslkey=REDACTED&sslmode=require"},
		{"clickhouse://u:p%40ss@ch:9000/x#frag-hunter2", "clickhouse://u:REDACTED@ch:9000/x"},
		{"https://ch:8443/?access_token=hunter2&X-Auth=hunter2", "https://ch:8443/?X-Auth=REDACTED&access_token=REDACTED"},
		{"host=db user=u password=hunter2", Redacted},
		{"hunter2", Redacted},
		{"postgres:hunter2@db", Redacted},
		{"postgres://db/x?bad=%zz&password=hunter2", Redacted},
		{"://hunter2", Redacted},
		{"https://ch:8443/?jwt=hunter2", "https://ch:8443/?jwt=REDACTED"},
		{"postgres://u:12/hunter2@db/x", Redacted},
		{"postgres://u:12?hunter2@db/x", Redacted},
		{"postgres://u:12#hunter2@db/x", Redacted},
		{"postgres://u:p%2Fhunter2@db/x", "postgres://u:REDACTED@db/x"},
	}
	for _, tt := range tests {
		if got := Redact(tt.in); got != tt.want {
			t.Errorf("Redact(%q) = %q, want %q", tt.in, got, tt.want)
		}
		if strings.Contains(Redact(tt.in), "hunter2") {
			t.Errorf("Redact(%q) leaks the secret", tt.in)
		}
	}
}

func TestWriteYAML(t *testing.T) {
	eff, err := Load([]Setting{
		{Key: "server.listen", Value: `127.0.0.1:9000`, Origin: "g.yaml:2"},
		{Key: "postgres.dsn", Value: "postgres://u:hunter2@db/x", Origin: "$GUMPTION_POSTGRES_DSN"}, //nolint:gosec // G101: a fake password the test checks is redacted
	})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := eff.WriteYAML(&b); err != nil {
		t.Fatal(err)
	}
	//nolint:gosec // G101: the expected output, whose passwords are redacted
	want := `# Effective configuration. Secrets are REDACTED; each comment says where the value came from.
server:
  listen: "127.0.0.1:9000" # g.yaml:2
postgres:
  dsn: "postgres://u:REDACTED@db/x" # $GUMPTION_POSTGRES_DSN
clickhouse:
  dsn: "clickhouse://gumption:REDACTED@127.0.0.1:9000/gumption" # default
`
	if b.String() != want {
		t.Errorf("YAML:\n%s\nwant:\n%s", b.String(), want)
	}
	if err := eff.WriteYAML(failingWriter{}); err == nil {
		t.Error("a write error was not returned")
	}
}

func TestYAMLScalar(t *testing.T) {
	for _, tt := range []struct{ typ, in, want string }{
		{"string", `a "b" \ c`, `"a \"b\" \\ c"`},
		{"string", "tab\there", `"tab\there"`},
		{"duration", "1m0s", `"1m0s"`},
		{"bool", "true", "true"},
		{"integer", "42", "42"},
	} {
		if got := yamlScalar(tt.typ, tt.in); got != tt.want {
			t.Errorf("yamlScalar(%s, %q) = %s, want %s", tt.typ, tt.in, got, tt.want)
		}
	}
}

func TestWriteReference(t *testing.T) {
	var b strings.Builder
	if err := WriteReference(&b); err != nil {
		t.Fatal(err)
	}
	doc := b.String()
	for _, k := range platform.ConfigKeys() {
		if !strings.Contains(doc, "| `"+k.Path+"` | `"+k.Env+"` | "+k.Type+" | ") {
			t.Errorf("the reference has no row for %s", k.Path)
		}
	}
	for _, s := range []string{"### server", "### postgres", "### clickhouse", "Secret. |", "gumption config validate"} {
		if !strings.Contains(doc, s) {
			t.Errorf("the reference does not contain %q", s)
		}
	}
	if mdCode("") != "(empty)" || mdCode("a|b") != "`a\\|b`" || mdCell("a|b") != `a\|b` {
		t.Error("table cells are not escaped")
	}
	if err := WriteReference(failingWriter{}); err == nil {
		t.Error("a write error was not returned")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errFailingWriter }

var errFailingWriter = errors.New("write failed")
