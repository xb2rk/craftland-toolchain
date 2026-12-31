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

// operatorDispatchAllowlist is a ratchet:
// direct operator dispatch (a switch case or equality
// comparison against an ast.Op*/ir.Op*/ir.AssignOp* selector)
// is banned in sema and emit outside the operator matrices,
// and in lower outside its ast->ir vocabulary translation.
// Keyed by slash path under internal/, then by function name
// ("*" = whole file, "<vars>" = package-level var tables), each
// with its reason. The matrices own the decisions; everyone
// else consumes verdicts. The existence check at the end
// forces the table to stay honest as code moves.
var operatorDispatchAllowlist = map[string]map[string]string{
	// The operator matrices themselves.
	"sema/operator_matrix.go": {"*": "operator typing matrix (ordered binary/unary rows, op-family + promotion tables) lives here by design"},
	"sema/compound.go":        {"*": "compound assignment ordered rows (TypeCompound verdicts) live here by design"},
	"emit/operators.go":       {"*": "operator wire matrix (opcode table, assign-base/token/vector-token/unary-shape tables, setter modes) lives here by design"},
	// Vector ABI name tables are data keyed by ast.BinaryOp;
	// vector binary typing rows live in sema/operator_matrix.go.
	"sema/vector.go": {"<vars>": "VectorABI intrinsic name tables keyed by binary op (sema owns ABI names; emit consumes tokens)"},
	// Lower only translates enum vocabulary ast->ir; it copies
	// checker verdicts and makes no typing/operator decision.
	"lower/expr.go": {
		"mapUnaryOp":  "ast->ir unary vocabulary translation, no operator decision",
		"mapBinaryOp": "ast->ir binary vocabulary translation, no operator decision",
	},
	"lower/stmt.go": {
		"mapAssignOp": "ast->ir assign vocabulary translation, no operator decision",
		"stmt":        "ast AssignOpEq shape discrimination for node lowering (plain vs compound); typing decision is sema's matrix",
	},
}

// opSelector reports whether e is an ast.Op*/ir.Op*/ir.AssignOp*
// operator selector — the dispatch vocabulary banned
// outside the matrices and the lower translations.
func opSelector(e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || (id.Name != "ast" && id.Name != "ir") {
		return false
	}
	name := sel.Sel.Name
	return strings.HasPrefix(name, "Op") || strings.HasPrefix(name, "AssignOp")
}

// TestOperatorMatrixSingleOwner:
// operator decisions (typing/promotion in sema, opcode/mode/
// shape in emit) are made by the data tables in
// sema/operator_matrix.go and emit/operators.go, not by
// switches or comparisons sprinkled through dispatchers.
// Scanned by AST over funcs and package-level var tables, so
// comments and strings never trip it; each exception is
// listed with its reason above.
func TestOperatorMatrixSingleOwner(t *testing.T) {
	root := compilerRoot(t)
	fset := token.NewFileSet()
	for _, dirName := range []string{"sema", "emit", "lower"} {
		dir := filepath.Join(root, "internal", dirName)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			rel := dirName + "/" + e.Name()
			path := filepath.Join(dir, e.Name())
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, skip := operatorDispatchAllowlist[rel]["*"]; skip {
				continue
			}
			for _, decl := range f.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					if d.Body == nil {
						continue
					}
					if _, skip := operatorDispatchAllowlist[rel][d.Name.Name]; skip {
						continue
					}
					scanOperatorNode(t, rel, d.Name.Name, d)
				case *ast.GenDecl:
					if _, skip := operatorDispatchAllowlist[rel]["<vars>"]; skip {
						continue
					}
					scanOperatorNode(t, rel, "<vars>", d)
				}
			}
		}
	}
	// Every allowlist entry must still match a real function
	// (or a whole file / var tables), so the table cannot
	// silently rot.
	for rel, funcs := range operatorDispatchAllowlist {
		path := filepath.Join(root, "internal", filepath.FromSlash(rel))
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Errorf("allowlist file %s: %v", rel, err)
			continue
		}
		foundFuncs := map[string]bool{}
		for _, decl := range f.Decls {
			if fd, ok := decl.(*ast.FuncDecl); ok {
				foundFuncs[fd.Name.Name] = true
			}
		}
		for fn := range funcs {
			if fn == "*" || fn == "<vars>" {
				continue
			}
			if !foundFuncs[fn] {
				t.Errorf("allowlist entry %s %s names no such function; remove or correct it", rel, fn)
			}
		}
	}
}

func scanOperatorNode(t *testing.T, rel, owner string, node ast.Node) {
	t.Helper()
	ast.Inspect(node, func(n ast.Node) bool {
		switch nd := n.(type) {
		case *ast.CaseClause:
			for _, expr := range nd.List {
				if opSelector(expr) {
					t.Errorf("%s %s: switch case on operator %s outside the operator matrices; add a table row in sema/operator_matrix.go or emit/operators.go",
						rel, owner, expr.(*ast.SelectorExpr).Sel.Name)
				}
			}
		case *ast.BinaryExpr:
			if nd.Op == token.EQL || nd.Op == token.NEQ {
				if opSelector(nd.X) || opSelector(nd.Y) {
					t.Errorf("%s %s: direct operator comparison outside the operator matrices; dispatch through the tables in sema/operator_matrix.go or emit/operators.go",
						rel, owner)
				}
			}
		}
		return true
	})
}
