package archguard_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

// idRangeOwnerDirs are the packages that own the ID range law
// (D6): dialect defines the constants and the IsAllocated/
// IsStock predicates, alloc does seed/ceiling arithmetic, and
// toolchain checks the snapshot UIDSeed ceiling at the parse
// boundary. Everywhere else, range questions are answered by
// the predicates, never by comparing against the raw constants.
var idRangeOwnerDirs = map[string]string{
	"dialect":   "range constants and predicates live here",
	"alloc":     "allocator seed/ceiling arithmetic (range owner)",
	"toolchain": "snapshot seed ceiling check at the JSON parse boundary",
}

// TestIDRangeSingleOwner enforces Phase 8 D6: no comparison
// against dialect.IDFloor / dialect.MaxStableID outside the
// range owners above. Scanned by AST over comparison operands
// (including .Uint64() conversions of the constants), so
// comments and strings never trip it.
func TestIDRangeSingleOwner(t *testing.T) {
	root := compilerRoot(t)
	fset := token.NewFileSet()
	base := filepath.Join(root, "internal")
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dirName := e.Name()
		if _, owner := idRangeOwnerDirs[dirName]; owner {
			continue
		}
		if dirName == "archguard" {
			continue
		}
		dir := filepath.Join(base, dirName)
		for _, fe := range mustReadDir(t, dir) {
			if fe.IsDir() || filepath.Ext(fe.Name()) != ".go" || len(fe.Name()) > 8 && fe.Name()[len(fe.Name())-8:] == "_test.go" {
				continue
			}
			rel := dirName + "/" + fe.Name()
			path := filepath.Join(dir, fe.Name())
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				be, ok := n.(*ast.BinaryExpr)
				if !ok {
					return true
				}
				switch be.Op {
				case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
				default:
					return true
				}
				if containsIDRangeConst(be.X) || containsIDRangeConst(be.Y) {
					t.Errorf("%s: comparison against dialect.IDFloor/MaxStableID outside the range owners; use dialect.ID predicates (IsAllocated/IsStock)", rel)
				}
				return true
			})
		}
	}
}

func mustReadDir(t *testing.T, dir string) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func containsIDRangeConst(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if found {
			return false
		}
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if ok && id.Name == "dialect" && (sel.Sel.Name == "IDFloor" || sel.Sel.Name == "MaxStableID") {
			found = true
			return false
		}
		return true
	})
	return found
}
