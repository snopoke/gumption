package identity_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"strings"
	"testing"
)

// repoRoot is the repository root, relative to this package.
const repoRoot = "../.."

// skipDirs hold no Go code of ours.
var skipDirs = map[string]bool{".git": true, "node_modules": true, "dist": true, ".coverage": true}

// roleFields are the fields that say what a user may do. Only the identity
// module may decide on them (docs/design.md -> Access model: "Authorisation
// lives in one place: identity.Authorize ... no other module checks roles").
var roleFields = map[string]bool{"InstanceAdmin": true, "Role": true}

// constructors make a Principal; outside identity only tests may call them,
// so no module can mint itself a principal and skip authentication.
var constructors = map[string]bool{"SessionPrincipal": true}

// TestAuthorizeIsTheOnlyCheck is the arch test of m1-008: no non-test Go
// file outside internal/identity reads a role field in a condition (if, for,
// switch, case, &&, ||, !, ==, !=) or constructs a Principal. Showing a role
// (copying it into a response) is allowed, and tests may assert on roles and
// build principals for fakes.
func TestAuthorizeIsTheOnlyCheck(t *testing.T) {
	root, err := os.OpenRoot(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	repo := root.FS()
	files := 0
	err = fs.WalkDir(repo, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] || path == "internal/identity" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		files++
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := fs.ReadFile(repo, path)
		if err != nil {
			return err
		}
		for _, v := range roleViolations(t, path, src) {
			t.Error(v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 50 {
		t.Fatalf("scanned %d Go files; the walk is not reaching the repository", files)
	}
}

// roleViolations returns one message per role check or Principal
// construction in src.
func roleViolations(t *testing.T, path string, src []byte) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	var out []string
	seen := make(map[token.Pos]bool) // a condition nested in a condition is reported once
	report := func(n ast.Node, what string) {
		if !seen[n.Pos()] {
			seen[n.Pos()] = true
			out = append(out, fset.Position(n.Pos()).String()+": "+what)
		}
	}
	checkCond := func(e ast.Expr) {
		if e == nil {
			return
		}
		ast.Inspect(e, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && roleFields[sel.Sel.Name] {
				report(sel, "reads "+sel.Sel.Name+" in a condition; call identity.Authorize instead")
			}
			return true
		})
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.IfStmt:
			checkCond(n.Cond)
		case *ast.ForStmt:
			checkCond(n.Cond)
		case *ast.SwitchStmt:
			checkCond(n.Tag)
		case *ast.CaseClause:
			for _, e := range n.List {
				checkCond(e)
			}
		case *ast.BinaryExpr:
			if n.Op == token.LAND || n.Op == token.LOR || n.Op == token.EQL || n.Op == token.NEQ {
				checkCond(n)
				return false
			}
		case *ast.UnaryExpr:
			if n.Op == token.NOT {
				checkCond(n)
				return false
			}
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && constructors[sel.Sel.Name] {
				report(n, "constructs a Principal; only identity's Service may")
			}
		}
		return true
	})
	return out
}

// TestRoleViolationsCatches is the checker's canary: each kind of violation
// is reported, and showing a role is not.
func TestRoleViolationsCatches(t *testing.T) {
	bad := `package p
func f(p P, u U) bool {
	if u.InstanceAdmin { return true }
	if ok && p.User().InstanceAdmin { return true }
	for !u.InstanceAdmin { break }
	switch u.Role { case "admin": }
	switch { case u.Role == "admin": }
	x := identity.SessionPrincipal(s)
	return u.InstanceAdmin || false
}`
	got := roleViolations(t, "bad.go", []byte(bad))
	if len(got) != 7 {
		t.Errorf("found %d violations, want 7:\n%s", len(got), strings.Join(got, "\n"))
	}
	good := `package p
func f(u U) Resp { return Resp{Admin: u.InstanceAdmin, Name: u.Name} }`
	if got := roleViolations(t, "good.go", []byte(good)); len(got) != 0 {
		t.Errorf("showing a role is allowed: %v", got)
	}
}
