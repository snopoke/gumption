package api_test

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The conventions api/openapi.yaml promises in its header comment
// (docs/design.md -> API design). Every operation added later is checked by
// the same code, so a new endpoint cannot skip them.

const specPath = "../../api/openapi.yaml"

// unversionedPaths are the operational endpoints outside /api/v1/.
var unversionedPaths = []string{"/healthz", "/readyz"}

var httpMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

// pathItemFields are the other keys an OpenAPI 3.1 Path Item may have.
var pathItemFields = []string{"summary", "description", "servers", "parameters", "$ref"}

// permission is "public" or "<resource>:<action>", e.g. "runs:read".
var permission = regexp.MustCompile(`^(public|[a-z][a-z_]*:[a-z][a-z_]*)$`)

type operation struct {
	ID         string         `yaml:"operationId"`
	Permission any            `yaml:"x-permission"`
	Responses  map[string]any `yaml:"responses"`
}

type spec struct {
	OpenAPI    string                          `yaml:"openapi"`
	Paths      map[string]map[string]yaml.Node `yaml:"paths"`
	Components struct {
		Parameters map[string]any `yaml:"parameters"`
		Responses  map[string]any `yaml:"responses"`
		Schemas    map[string]any `yaml:"schemas"`
	} `yaml:"components"`
}

func loadSpec(t *testing.T, data []byte) spec {
	t.Helper()
	var s spec
	if err := yaml.Unmarshal(data, &s); err != nil {
		t.Fatalf("parse spec: %v", err)
	}
	return s
}

// operationProblems returns one line per convention an operation breaks.
func operationProblems(s spec) []string {
	var out []string
	ids := map[string]string{}
	for _, path := range sortedKeys(s.Paths) {
		item := s.Paths[path]
		if !strings.HasPrefix(path, "/api/v1/") && !slices.Contains(unversionedPaths, path) {
			out = append(out, fmt.Sprintf("%s: path must start with /api/v1/", path))
		}
		for _, method := range sortedKeys(item) {
			if !slices.Contains(httpMethods, method) {
				if !slices.Contains(pathItemFields, method) {
					// "GET" or "Get" is not an operation to OpenAPI, so it
					// would escape every check here.
					out = append(out, fmt.Sprintf("%s: unknown path item key %q", path, method))
				}
				continue
			}
			node := item[method]
			var op operation
			where := strings.ToUpper(method) + " " + path
			if err := node.Decode(&op); err != nil {
				out = append(out, fmt.Sprintf("%s: %v", where, err))
				continue
			}
			out = append(out, checkOperation(where, op, ids)...)
		}
	}
	return out
}

func checkOperation(where string, op operation, ids map[string]string) []string {
	var out []string
	if op.ID == "" {
		out = append(out, where+": no operationId")
	} else if prev, dup := ids[op.ID]; dup {
		out = append(out, fmt.Sprintf("%s: operationId %q already used by %s", where, op.ID, prev))
	} else {
		ids[op.ID] = where
	}
	perm, ok := op.Permission.(string)
	switch {
	case op.Permission == nil:
		out = append(out, where+": no x-permission")
	case !ok || !permission.MatchString(perm):
		out = append(out, fmt.Sprintf("%s: x-permission %v is not \"public\" or \"<resource>:<action>\"", where, op.Permission))
	}
	if !refersTo(op.Responses["default"], "#/components/responses/Problem") {
		out = append(out, where+": default response must be $ref #/components/responses/Problem")
	}
	return out
}

func refersTo(v any, ref string) bool {
	m, ok := v.(map[string]any)
	return ok && m["$ref"] == ref
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func TestEveryOperationFollowsConventions(t *testing.T) {
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	s := loadSpec(t, data)
	if !strings.HasPrefix(s.OpenAPI, "3.1.") {
		t.Errorf("openapi = %q, want 3.1.x", s.OpenAPI)
	}
	n := 0
	for _, item := range s.Paths {
		for m := range item {
			if slices.Contains(httpMethods, m) {
				n++
			}
		}
	}
	if n == 0 {
		t.Fatal("spec has no operations")
	}
	for _, p := range operationProblems(s) {
		t.Error(p)
	}
	t.Logf("%d operations checked", n)
}

func TestSharedComponentsExist(t *testing.T) {
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	s := loadSpec(t, data)
	for _, name := range []string{"Cursor", "Limit"} {
		if s.Components.Parameters[name] == nil {
			t.Errorf("components.parameters.%s missing (cursor pagination)", name)
		}
	}
	for _, name := range []string{"Problem", "ProblemItem", "PageInfo"} {
		if s.Components.Schemas[name] == nil {
			t.Errorf("components.schemas.%s missing", name)
		}
	}
	problem, ok := s.Components.Responses["Problem"].(map[string]any)
	if !ok {
		t.Fatal("components.responses.Problem missing")
	}
	content, ok := problem["content"].(map[string]any)
	if !ok || content["application/problem+json"] == nil {
		t.Error("components.responses.Problem must be application/problem+json (RFC 9457)")
	}
}

// The checker itself must catch each broken convention; otherwise a passing
// TestEveryOperationFollowsConventions proves nothing.
func TestCheckerCatchesBrokenOperations(t *testing.T) {
	const good = `
      operationId: listRuns
      x-permission: runs:read
      responses:
        default: {$ref: "#/components/responses/Problem"}`
	tests := []struct {
		name, path, op, want string
	}{
		{"ok", "/api/v1/runs", good, ""},
		{"ok public", "/healthz", strings.Replace(good, "runs:read", "public", 1), ""},
		{"no x-permission", "/api/v1/runs", strings.Replace(good, "x-permission: runs:read", "", 1), "no x-permission"},
		{"empty x-permission", "/api/v1/runs", strings.Replace(good, "runs:read", `""`, 1), "is not"},
		{"list x-permission", "/api/v1/runs", strings.Replace(good, "runs:read", "[runs:read]", 1), "is not"},
		{"bad x-permission", "/api/v1/runs", strings.Replace(good, "runs:read", "Runs Read", 1), "is not"},
		{"no operationId", "/api/v1/runs", strings.Replace(good, "operationId: listRuns", "", 1), "no operationId"},
		{"unversioned", "/runs", good, "must start with /api/v1/"},
		{"no problem default", "/api/v1/runs", strings.Replace(good, "default:", `"500":`, 1), "default response"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := "openapi: 3.1.0\npaths:\n  " + tt.path + ":\n    get:" + tt.op + "\n"
			got := strings.Join(operationProblems(loadSpec(t, []byte(doc))), "\n")
			if tt.want == "" && got != "" {
				t.Errorf("unexpected problems: %s", got)
			}
			if tt.want != "" && !strings.Contains(got, tt.want) {
				t.Errorf("problems = %q, want one containing %q", got, tt.want)
			}
		})
	}
	t.Run("every method is checked", func(t *testing.T) {
		// Spelled out, not httpMethods: the test must not trust the list it checks.
		for _, m := range []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"} {
			doc := "openapi: 3.1.0\npaths:\n  /api/v1/runs:\n    " + m + ":" + strings.Replace(good, "x-permission: runs:read", "", 1) + "\n"
			got := strings.Join(operationProblems(loadSpec(t, []byte(doc))), "\n")
			if !strings.Contains(got, strings.ToUpper(m)+" /api/v1/runs: no x-permission") {
				t.Errorf("%s: problems = %q", m, got)
			}
		}
	})
	t.Run("upper-case method and path item fields", func(t *testing.T) {
		doc := "openapi: 3.1.0\npaths:\n  /api/v1/runs:\n    summary: Runs\n    parameters: []\n    GET:" + good + "\n"
		got := strings.Join(operationProblems(loadSpec(t, []byte(doc))), "\n")
		if got != `/api/v1/runs: unknown path item key "GET"` {
			t.Errorf("problems = %q", got)
		}
	})
	t.Run("duplicate operationId", func(t *testing.T) {
		doc := "openapi: 3.1.0\npaths:\n  /api/v1/a:\n    get:" + good + "\n  /api/v1/b:\n    get:" + good + "\n"
		got := strings.Join(operationProblems(loadSpec(t, []byte(doc))), "\n")
		if !strings.Contains(got, "already used") {
			t.Errorf("problems = %q", got)
		}
	})
}
