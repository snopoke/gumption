package ingest_test

// The wire contract (schema/event.v1.json) and the Go validator ingest uses
// (domain.ParseEvent) must accept and reject exactly the same events. This
// test lives in ingest, the module that receives the wire format, because
// domain may not import third-party modules, even in tests (.go-arch-lint.yml).

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/snopoke/gumption/internal/domain"
)

const schemaDir = "../../schema"

func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	file, err := filepath.Abs(filepath.Join(schemaDir, "event.v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat() // the schema's description assumes date-time assertion
	s, err := c.Compile(file)
	if err != nil {
		t.Fatalf("compile schema: %v", err)
	}
	return s
}

// schemaAccepts validates one NDJSON line against the schema. A line that is
// not JSON at all is rejected, as the ingest endpoint does.
func schemaAccepts(s *jsonschema.Schema, line []byte) bool {
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(line))
	if err != nil {
		return false
	}
	return s.Validate(v) == nil
}

func domainAccepts(line []byte) bool {
	_, err := domain.ParseEvent(line)
	return err == nil
}

func readFixtures(t *testing.T, kind string) map[string][]byte {
	t.Helper()
	fsys := os.DirFS(filepath.Join(schemaDir, "fixtures"))
	paths, err := fs.Glob(fsys, kind+"/*.json")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no fixtures in %s (%v)", kind, err)
	}
	out := make(map[string][]byte, len(paths))
	for _, p := range paths {
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			t.Fatal(err)
		}
		out[strings.TrimSuffix(path.Base(p), ".json")] = data
	}
	return out
}

// TestSchemaAndDomainAgreeOnFixtures is verification step 2 of m0-004: every
// fixture is validated by both, the results agree, and they match the
// fixture's directory.
func TestSchemaAndDomainAgreeOnFixtures(t *testing.T) {
	s := compileSchema(t)
	for _, kind := range []string{"valid", "invalid"} {
		want := kind == "valid"
		for name, data := range readFixtures(t, kind) {
			t.Run(kind+"/"+name, func(t *testing.T) {
				if got := schemaAccepts(s, data); got != want {
					t.Errorf("schema accepts = %v, want %v", got, want)
				}
				if got := domainAccepts(data); got != want {
					t.Errorf("domain.ParseEvent accepts = %v, want %v", got, want)
				}
			})
		}
	}
}

// TestSchemaAndDomainAgreeOnHugeExponents covers the limit of big.Rat, which
// the schema validator reads numbers with: a non-zero number whose decimal
// exponent, less its fraction digits, is beyond ±1,000,000. Each line is
// about 1 MB and takes the validator about 2 s (this test adds ~9 s to
// just check), so they are not in the mutation set.
func TestSchemaAndDomainAgreeOnHugeExponents(t *testing.T) {
	s := compileSchema(t)
	base := readFixtures(t, "valid")["type-succeeded"]
	zeros := func(n int) string { return strings.Repeat("0", n) }
	for _, c := range []struct {
		num  string
		want bool
	}{
		{"1" + zeros(1_000_000) + "e-1000000", true}, {"1." + zeros(1_000_000), true}, // limit: integral, accepted
		{"1" + zeros(1_000_001) + "e-1000001", false}, {"1." + zeros(1_000_001), false}, // past it: rejected
	} {
		line, ok := mutate(t, base, "duration_ms", json.Number(c.num))
		if !ok {
			t.Fatal("type-succeeded fixture has no top-level object")
		}
		// Both verdicts are checked against want, so the two sides cannot
		// agree by both rejecting a number that is meant to be accepted.
		if sa, da := schemaAccepts(s, line), domainAccepts(line); sa != c.want || da != c.want {
			t.Errorf("duration_ms = %.12s... (%d bytes): schema accepts %v, domain accepts %v, want %v",
				c.num, len(c.num), sa, da, c.want)
		}
	}
}

// mutationPaths are the fields the mutation test rewrites; a path may reach
// into the error object, its first stack frame and the tags.
var mutationPaths = []string{
	"v", "event_id", "type", "ts", "task_id", "attempt", "task_name", "queue", "env",
	"worker_id", "duration_ms", "tags", "tags.tenant", "error", "error.type", "error.message",
	"error.stack", "error.stack.0", "error.stack.0.filename", "error.stack.0.function",
	"error.stack.0.module", "error.stack.0.lineno", "error.stack.0.context_line",
	"error.stack.0.in_app", "error.fingerprint",
}

// mutationValues mixes every JSON kind with values at and just past each
// limit of the protocol, so a rule that one side has and the other lacks
// shows up as a disagreement.
func mutationValues() []any {
	values := []any{
		nil, true, false, []any{}, map[string]any{}, []any{map[string]any{}},
		map[string]any{"type": "E"}, map[string]any{"type": ""}, map[string]any{"k": 1},
		"0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a77", "0193f0c2-6b1e-4a3c-9f00-5d2b8c4e1a77",
		"2026-11-25T18:04:11Z", "2026-11-25T18:04:11Z\n", "0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a77\n",
		"2026-02-30T18:04:11Z", "1969-12-31T23:59:59Z", "2026-11-25T18:04:11",
	}
	for _, n := range []string{
		"-1", "0", "1", "2", "2.0", "1.5", "1e3", "2147483647", "2147483648",
		"9007199254740991", "9007199254740992", "-0.0", "1e-1",
		// Extreme exponents: int64 overflow in the domain parser, and
		// exponents the schema validator's big.Rat cannot read.
		"1e9223372036854775807", "-1e9223372036854775807", "12e9223372036854775806",
		"0e99999999999999999999", "0e-99999999999999999999", "-0e99999999999999999999",
		"0.000e99999999999999999999", "0e9223372036854775807", "0e-9223372036854775808",
		"1e-9223372036854775808", "10e-1",
	} {
		values = append(values, json.Number(n))
	}
	for _, typ := range domain.EventTypes() {
		values = append(values, string(typ))
	}
	for _, n := range []int{0, 1, 64, 65, 128, 129, 200, 201, 255, 256, 257, 512, 513, 8192, 8193} {
		values = append(values, strings.Repeat("é", n))
	}
	return append(values, map[string]any{strings.Repeat("k", 65): "v"}, deleteField{})
}

// deleteField as a mutation value removes the field instead of setting it.
type deleteField struct{}

// TestSchemaAndDomainAgreeOnMutations rewrites one field of each small valid
// fixture at a time, with every mutation value, and requires the schema and
// the domain validator to reach the same verdict on each result.
func TestSchemaAndDomainAgreeOnMutations(t *testing.T) {
	s := compileSchema(t)
	fixtures := readFixtures(t, "valid")
	names := make([]string, 0, len(fixtures))
	for name, data := range fixtures {
		if len(data) < 4096 { // skip the limit fixtures; they are large
			names = append(names, name)
		}
	}
	slices.Sort(names)
	values := mutationValues()
	checked := 0
	for _, name := range names {
		for _, path := range mutationPaths {
			for _, value := range values {
				line, ok := mutate(t, fixtures[name], path, value)
				if !ok {
					continue
				}
				checked++
				if sa, da := schemaAccepts(s, line), domainAccepts(line); sa != da {
					t.Errorf("%s: %s = %v: schema accepts %v, domain accepts %v\n%s",
						name, path, value, sa, da, line)
				}
			}
		}
	}
	t.Logf("%d mutated events checked", checked)
}

// mutate sets field (a dotted path) in the JSON document to value (or deletes it) and returns
// the re-encoded line. ok is false when the path's parent does not exist.
func mutate(t *testing.T, data []byte, field string, value any) ([]byte, bool) {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(field, ".")
	parent := doc
	for _, p := range parts[:len(parts)-1] {
		if parent = child(parent, p); parent == nil {
			return nil, false
		}
	}
	if !set(parent, parts[len(parts)-1], value) {
		return nil, false
	}
	line, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return line, true
}

func child(node any, key string) any {
	switch n := node.(type) {
	case map[string]any:
		return n[key]
	case []any:
		if key == "0" && len(n) > 0 {
			return n[0]
		}
	}
	return nil
}

func set(node any, key string, value any) bool {
	switch n := node.(type) {
	case map[string]any:
		if _, del := value.(deleteField); del {
			delete(n, key)
		} else {
			n[key] = value
		}
		return true
	case []any:
		if _, del := value.(deleteField); key != "0" || len(n) == 0 || del {
			return false
		}
		n[0] = value
		return true
	}
	return false
}
