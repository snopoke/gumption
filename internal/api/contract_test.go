package api_test

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// specPath is the API contract, relative to this package.
const specPath = "../../api/openapi.yaml"

// rootPaths are the only paths allowed outside a versioned prefix: the probes
// load balancers and orchestrators call.
var rootPaths = []string{"/healthz", "/readyz"}

// versionPrefixes are the prefixes every other path must start with
// (docs/design.md -> API design: /api/v1; ingest: /ingest/v1).
var versionPrefixes = []string{"/api/v1/", "/ingest/v1/"}

// permissionPattern is the x-permission grammar: `public`, or
// `<resource>:<action>` as identity.Authorize names actions
// (docs/api/conventions.md).
var permissionPattern = regexp.MustCompile(`^(public|[a-z][a-z0-9_-]*:[a-z][a-z0-9_-]*)$`)

const problemRef = "#/components/schemas/Problem"

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile(specPath)
	if err != nil {
		t.Fatalf("load %s: %v", specPath, err)
	}
	return doc
}

type operation struct {
	method, path string
	op           *openapi3.Operation
}

func (o operation) String() string { return o.method + " " + o.path }

func operations(t *testing.T, doc *openapi3.T) []operation {
	t.Helper()
	var ops []operation
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			ops = append(ops, operation{method, path, op})
		}
	}
	if len(ops) == 0 {
		t.Fatal("the spec has no operations")
	}
	return ops
}

func TestSpecIsValidOpenAPI31(t *testing.T) {
	doc := loadSpec(t)
	if !strings.HasPrefix(doc.OpenAPI, "3.1.") {
		t.Errorf("openapi = %q, want 3.1.x (docs/design.md -> API design)", doc.OpenAPI)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Errorf("invalid spec: %v", err)
	}
}

// TestEveryOperationDeclaresPermission is the guardrail of docs/design.md ->
// Access model and Mechanical guardrails 8: every operation declares the
// permission it needs, and only `public` operations skip authentication.
func TestEveryOperationDeclaresPermission(t *testing.T) {
	for _, o := range operations(t, loadSpec(t)) {
		raw, ok := o.op.Extensions["x-permission"]
		if !ok {
			t.Errorf("%v: no x-permission", o)
			continue
		}
		perm, ok := raw.(string)
		if !ok || !permissionPattern.MatchString(perm) {
			t.Errorf("%v: x-permission %#v does not match %s", o, raw, permissionPattern)
			continue
		}
		anonymous := o.op.Security != nil && len(*o.op.Security) == 0
		switch {
		case perm == "public" && !anonymous:
			t.Errorf("%v: x-permission public needs `security: []`", o)
		case perm != "public" && anonymous:
			t.Errorf("%v: `security: []` is only for x-permission public, not %q", o, perm)
		}
	}
}

func TestPathsUseVersionPrefix(t *testing.T) {
	for path := range loadSpec(t).Paths.Map() {
		if slices.Contains(rootPaths, path) {
			continue
		}
		if !slices.ContainsFunc(versionPrefixes, func(p string) bool { return strings.HasPrefix(path, p) }) {
			t.Errorf("%s: path must start with one of %v", path, versionPrefixes)
		}
	}
}

// TestErrorResponsesAreProblemDetails: every 4xx, 5xx and default response
// is RFC 9457 problem details, built on the shared Problem schema.
func TestErrorResponsesAreProblemDetails(t *testing.T) {
	for _, o := range operations(t, loadSpec(t)) {
		for code, ref := range o.op.Responses.Map() {
			if !isErrorStatus(code) {
				continue
			}
			resp := ref.Value
			if len(resp.Content) != 1 || resp.Content.Get("application/problem+json") == nil {
				t.Errorf("%v %s: error responses have exactly one content type, application/problem+json", o, code)
				continue
			}
			if !isProblem(resp.Content.Get("application/problem+json").Schema) {
				t.Errorf("%v %s: schema must be %s or an allOf that includes it", o, code, problemRef)
			}
		}
	}
}

func isErrorStatus(code string) bool {
	return code == "default" || strings.HasPrefix(code, "4") || strings.HasPrefix(code, "5")
}

func isProblem(s *openapi3.SchemaRef) bool {
	if s == nil {
		return false
	}
	if s.Ref == problemRef {
		return true
	}
	return s.Value != nil && slices.ContainsFunc(s.Value.AllOf, func(a *openapi3.SchemaRef) bool { return a.Ref == problemRef })
}

// TestSharedConventionsExist keeps the shared components that later
// operations build on (docs/api/conventions.md).
func TestSharedConventionsExist(t *testing.T) {
	c := loadSpec(t).Components
	for _, name := range []string{"Problem", "PageInfo", "Timestamp", "DurationMs"} {
		if c.Schemas[name] == nil {
			t.Errorf("components.schemas.%s missing", name)
		}
	}
	for _, name := range []string{"Cursor", "Limit", "Project"} {
		if c.Parameters[name] == nil {
			t.Errorf("components.parameters.%s missing", name)
		}
	}
	if p := c.Schemas["Problem"]; p != nil {
		for _, f := range []string{"type", "title", "status"} {
			if !slices.Contains(p.Value.Required, f) {
				t.Errorf("Problem.%s must be required (RFC 9457)", f)
			}
		}
	}
	for _, s := range []string{"sessionCookie", "bearerToken"} {
		if c.SecuritySchemes[s] == nil {
			t.Errorf("components.securitySchemes.%s missing", s)
		}
	}
}

func TestDefaultSecurityRequiresAuthentication(t *testing.T) {
	sec := loadSpec(t).Security
	if len(sec) == 0 {
		t.Fatal("top-level security is empty: new operations would be anonymous by default")
	}
	for _, req := range sec {
		if len(req) == 0 {
			t.Errorf("top-level security has an empty requirement, which allows anonymous access")
		}
	}
}
