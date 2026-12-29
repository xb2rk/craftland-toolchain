package archguard_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStringlySurfacesBanned enforces Phase 8R Inc7: the stringly
// surfaces that increment retired must not creep back —
//   - hand-copied sorted-key helpers outside contract (the one
//     owner is contract.SortedKeys);
//   - validate declarations keyed by space-name strings
//     (registration is by wire.Field via wire.IDSpaceOf rows);
//   - builtin role dispatch by comparing type-name strings to
//     "EventID"/"PropID" (roles derive from carrier identity
//     through dialect.CarrierByName, compared as handles).
//
// Scanned by AST over non-test sources, so string literals in
// comments or diagnostics never trip it.
func TestStringlySurfacesBanned(t *testing.T) {
	root := compilerRoot(t)
	fset := token.NewFileSet()
	bannedKeyFuncs := map[string]bool{
		"sortedKeys": true, "sortedStringKeys": true, "sortedKeys2": true,
	}
	bannedCarrierNames := map[string]bool{"EventID": true, "PropID": true}

	var walk func(dir string)
	walk = func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			if e.IsDir() {
				if e.Name() != "testdata" {
					walk(p)
				}
				continue
			}
			if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			rel, _ := filepath.Rel(root, p)
			f, err := parser.ParseFile(fset, p, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			isContract := f.Name.Name == "contract"
			for _, decl := range f.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				if !isContract && bannedKeyFuncs[fd.Name.Name] {
					t.Errorf("%s: hand-copied key sorter %s; use contract.SortedKeys (the one owner, 8R Inc7)", rel, fd.Name.Name)
				}
				if fd.Body == nil {
					continue
				}
				ast.Inspect(fd, func(n ast.Node) bool {
					be, ok := n.(*ast.BinaryExpr)
					if !ok || (be.Op != token.EQL && be.Op != token.NEQ) {
						return true
					}
					for _, side := range []ast.Expr{be.X, be.Y} {
						lit, ok := side.(*ast.BasicLit)
						if ok && lit.Kind == token.STRING {
							v := strings.Trim(lit.Value, "\"`")
							if bannedCarrierNames[v] {
								t.Errorf("%s %s: builtin carrier compared by name string %q; resolve via dialect.CarrierByName and compare handles (8R Inc7)", rel, fd.Name.Name, v)
							}
						}
					}
					return true
				})
				// validate: declare() calls must take a
				// wire.Field, never a bare space-name string.
				if f.Name.Name == "validate" {
					ast.Inspect(fd, func(n ast.Node) bool {
						call, ok := n.(*ast.CallExpr)
						if !ok || len(call.Args) == 0 {
							return true
						}
						sel, ok := call.Fun.(*ast.SelectorExpr)
						if ok && sel.Sel.Name == "declare" {
							if _, isStr := call.Args[0].(*ast.BasicLit); isStr {
								t.Errorf("%s %s: validate declare by stringly space; register by wire.Field (wire.IDSpaceOf rows, 8R Inc7)", rel, fd.Name.Name)
							}
						}
						return true
					})
				}
			}
		}
	}
	walk(filepath.Join(root, "internal"))
}
