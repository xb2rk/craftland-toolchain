package archguard_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Complexity budgets: measurements of the diseases the
// refactor phases actually had, kept as hard caps so they
// cannot silently regrow. Raising a cap means editing the
// constant here with the reason in the same commit.

// TestNoProductionDeadHelpers fails when an unexported
// top-level func or method in a non-test source file has no
// reference anywhere in non-test sources. References count
// identifier and selector occurrences by name (interface
// satisfaction and method values included); the decl sites
// themselves account for one occurrence per declaration.
func TestNoProductionDeadHelpers(t *testing.T) {
	root := compilerRoot(t)
	fset := token.NewFileSet()
	decls := map[string]int{}
	refs := map[string]int{}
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
			f, err := parser.ParseFile(fset, p, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, decl := range f.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || ast.IsExported(fd.Name.Name) || fd.Name.Name == "init" {
					continue
				}
				decls[fd.Name.Name]++
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					refs[id.Name]++
				}
				return true
			})
		}
	}
	walk(filepath.Join(root, "internal"))
	walk(filepath.Join(root, "cmd"))
	var dead []string
	for name, n := range decls {
		if refs[name] <= n {
			dead = append(dead, name)
		}
	}
	sort.Strings(dead)
	for _, name := range dead {
		t.Errorf("unexported helper %s has no production references; delete it or use it", name)
	}
}

// registryMethodBudget caps exported methods on
// *sema.Registry. The registry is the read-only snapshot
// facade; new surface should go through existing owners
// (facts, decl infos, candidates) instead of growing it.
const registryMethodBudget = 25 // +1 Index() for the editor symbol-index export (read-only snapshot surface); measured after demoting sema-only methods to unexported; raise only with a reason in the same commit

func TestRegistryMethodBudget(t *testing.T) {
	root := compilerRoot(t)
	fset := token.NewFileSet()
	dir := filepath.Join(root, "internal", "sema")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Recv == nil || !ast.IsExported(fd.Name.Name) {
				continue
			}
			if isRegistryRecv(fd) {
				count++
			}
		}
	}
	if count > registryMethodBudget {
		t.Errorf("Registry exported methods = %d, budget %d; route new surface through existing owners or raise the cap with a reason", count, registryMethodBudget)
	}
}

func isRegistryRecv(fd *ast.FuncDecl) bool {
	for _, field := range fd.Recv.List {
		t := field.Type
		if star, ok := t.(*ast.StarExpr); ok {
			t = star.X
		}
		if id, ok := t.(*ast.Ident); ok && id.Name == "Registry" {
			return true
		}
	}
	return false
}

// TestNoValueOfReconstruction pins the Phase-4 deletion:
// checker operand values flow from checkExprBinding
// returns, never from a valueOf-style side-map rebuild.
func TestNoValueOfReconstruction(t *testing.T) {
	root := compilerRoot(t)
	fset := token.NewFileSet()
	dir := filepath.Join(root, "internal", "sema")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == "valueOf" {
				t.Errorf("%s: valueOf reconstruction returned; consume checkExprBinding values instead", filepath.Base(p))
				return false
			}
			return true
		})
	}
}
