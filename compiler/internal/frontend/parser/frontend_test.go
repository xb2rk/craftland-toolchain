package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/source"
)

func parseSrc(t *testing.T, name, src string) (*ast.File, *contract.Bag) {
	t.Helper()
	bag := &contract.Bag{}
	f := ParseFile(source.File{ID: 1, Path: name + ".fcg", Bytes: []byte(src)}, bag)
	if f == nil {
		t.Fatalf("%s: nil file", name)
	}
	return f, bag
}

func mustParse(t *testing.T, name, src string) *ast.File {
	t.Helper()
	f, bag := parseSrc(t, name, src)
	if bag.HasErrors() {
		t.Fatalf("%s: diags: %+v", name, bag.Items())
	}
	return f
}

func mustFail(t *testing.T, name, src string) *contract.Bag {
	t.Helper()
	_, bag := parseSrc(t, name, src)
	if !bag.HasErrors() {
		t.Fatalf("%s: expected diagnostics, got none", name)
	}
	return bag
}

func graphFunc(t *testing.T, f *ast.File, bodyIdx int) *ast.FuncDecl {
	t.Helper()
	if f.Graph == nil {
		t.Fatalf("expected graph file, kind=%v", f.Kind)
	}
	fn, ok := f.Graph.Body[bodyIdx].(*ast.FuncDecl)
	if !ok {
		t.Fatalf("body[%d] is %T, want *ast.FuncDecl", bodyIdx, f.Graph.Body[bodyIdx])
	}
	return fn
}

func fixtureDir(t *testing.T, sub string) string {
	t.Helper()
	// package dir: internal/frontend/parser -> module root is ../../..
	dir := filepath.Join("..", "..", "..", "testdata", "corpus_v1", "frontend-lexer-parser", sub)
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func TestFrontendCorpusValid(t *testing.T) {
	dir := fixtureDir(t, "valid")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatalf("no valid fixtures in %s", dir)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			bag := &contract.Bag{}
			f := ParseFile(source.File{ID: 1, Path: name, Bytes: b}, bag)
			if f == nil {
				t.Fatalf("nil file")
			}
			if bag.HasErrors() {
				t.Fatalf("diags: %+v", bag.Items())
			}
		})
	}
}

func TestFrontendCorpusInvalid(t *testing.T) {
	dir := fixtureDir(t, "invalid")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if filepath.Ext(name) != ".fcg" && filepath.Ext(name) != ".fcc" {
			continue // cases.json pins these files; not a source file
		}
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			bag := &contract.Bag{}
			f := ParseFile(source.File{ID: 1, Path: name, Bytes: b}, bag)
			if f == nil {
				t.Fatalf("nil file (recovery must still return a tree)")
			}
			if !bag.HasErrors() {
				t.Fatalf("expected diagnostics, got none")
			}
			for _, d := range bag.Items() {
				if d.Phase != contract.PhaseFrontend || d.Span.File != 1 {
					t.Fatalf("diag not frontend/typed-span: %+v", d)
				}
			}
		})
	}
}

func TestParseGraphMinimal(t *testing.T) {
	f := mustParse(t, "minimal", "graph Main {\n  func Add(a int, b int) int {\n    return a + b\n  }\n}")
	if f.Kind != ast.GraphFileKind || f.Graph.Name != "Main" {
		t.Fatalf("file=%+v", f)
	}
	fn := graphFunc(t, f, 0)
	if fn.Name != "Add" || len(fn.Sig.Params) != 2 || fn.Sig.Result == nil {
		t.Fatalf("fn=%+v", fn)
	}
	ret := fn.Body.Stmts[0].(*ast.ReturnStmt)
	bin := ret.Value.(*ast.BinaryExpr)
	if bin.Op != ast.OpAdd {
		t.Fatalf("expr=%T %+v", ret.Value, ret.Value)
	}
	if bin.Span().File != 1 || bin.Span().Path != "minimal.fcg" {
		t.Fatalf("span not wired to snapshot file: %+v", bin.Span())
	}
}

func TestParseCastBindsTightest(t *testing.T) {
	// GRAMMAR 8.1: a + b as float == a + (b as float)
	f := mustParse(t, "cast_tight", "graph G {\n  func F() {\n    var x float = a + b as float\n  }\n}")
	fn := graphFunc(t, f, 0)
	decl := fn.Body.Stmts[0].(*ast.VarDeclStmt).Decl
	bin, ok := decl.Init.(*ast.BinaryExpr)
	if !ok || bin.Op != ast.OpAdd {
		t.Fatalf("init=%T %+v", decl.Init, decl.Init)
	}
	if _, ok := bin.Right.(*ast.CastExpr); !ok {
		t.Fatalf("right=%T, want *ast.CastExpr", bin.Right)
	}
}

func TestParseShiftBelowAdditive(t *testing.T) {
	f := mustParse(t, "shift_prec", "graph G {\n  func F() {\n    var x int = a << b + c\n  }\n}")
	fn := graphFunc(t, f, 0)
	decl := fn.Body.Stmts[0].(*ast.VarDeclStmt).Decl
	bin := decl.Init.(*ast.BinaryExpr)
	if bin.Op != ast.OpShl {
		t.Fatalf("op=%v want Shl", bin.Op)
	}
	if _, ok := bin.Right.(*ast.BinaryExpr); !ok {
		t.Fatalf("right=%T, want additive BinaryExpr", bin.Right)
	}
}

func TestParseForClauseAndRange(t *testing.T) {
	f := mustParse(t, "for_forms", "graph G {\n  func F() {\n    for i = 0, count, 1 {\n    }\n    for k, v in items {\n    }\n  }\n}")
	fn := graphFunc(t, f, 0)
	c0 := fn.Body.Stmts[0].(*ast.ForStmt)
	if c0.Clause == nil || c0.Clause.Var != "i" || c0.Clause.Step == nil {
		t.Fatalf("clause=%+v", c0.Clause)
	}
	c1 := fn.Body.Stmts[1].(*ast.ForStmt)
	if c1.Range == nil || c1.Range.Key != "k" || c1.Range.Value != "v" {
		t.Fatalf("range=%+v", c1.Range)
	}
}

func TestParseHeaderKind(t *testing.T) {
	f := mustParse(t, "header_kind", "define MyType: int\nenum E {\n  A\n}\n")
	if f.Kind != ast.HeaderFileKind || f.Graph != nil || len(f.HeaderDecls) != 2 {
		t.Fatalf("kind=%v graph=%v decls=%d", f.Kind, f.Graph, len(f.HeaderDecls))
	}
}

func TestParseEventChainSegments(t *testing.T) {
	f := mustParse(t, "event_two_seg", "graph G {\n  event A.B(x int) {\n  }\n}")
	ev, ok := f.Graph.Body[0].(*ast.EventListenerDecl)
	if !ok {
		t.Fatalf("body[0]=%T", f.Graph.Body[0])
	}
	if len(ev.Segments) != 2 || ev.Segments[0] != "A" || ev.Segments[1] != "B" {
		t.Fatalf("segments=%v", ev.Segments)
	}
	mustFail(t, "event_three_seg", "graph G {\n  event A.B.C(x int) {\n  }\n}")
}

func TestParseGenericVsComparisonAmbiguity(t *testing.T) {
	// GRAMMAR 11.1: List<int> type vs a < b comparison by context.
	mustParse(t, "generic_type", "graph G {\n  func F(x List<int>) bool {\n    return a < b\n  }\n}")
	mustParse(t, "generic_expr", "graph G {\n  func F() {\n    var p float = thisEntity<Transform>.Position\n  }\n}")
}

func TestParseDeepNestingGuarded(t *testing.T) {
	cases := map[string]string{
		"parens":  "graph G {\n  func F() int {\n    return " + strings.Repeat("(", 5000) + "1" + strings.Repeat(")", 5000) + "\n  }\n}",
		"unary":   "graph G {\n  func F() bool {\n    return " + strings.Repeat("!", 5000) + "x\n  }\n}",
		"generic": "graph G {\n  func F(a " + strings.Repeat("List<", 2000) + "int" + strings.Repeat(">", 2000) + ") {\n  }\n}",
		"blocks":  "graph G {\n  func F() {\n" + strings.Repeat("    {\n", 1000) + strings.Repeat("    }\n", 1000) + "  }\n}",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			_, bag := parseSrc(t, name, src)
			if !bag.HasErrors() {
				t.Fatalf("expected depth diagnostics")
			}
		})
	}
	mustParse(t, "nested_ok", "graph G {\n  func F() int {\n    return (((1 + 2)))\n  }\n}")
}

func TestParseRecoveryContinuesAfterBrokenStatements(t *testing.T) {
	// Two broken statements in F, then a good statement and a good
	// function after. Recovery must (a) diagnose, (b) still parse the
	// following function, (c) not cascade one diagnostic per token.
	bag := mustFail(t, "recovery", "graph G {\n  func F() {\n    var x: int = 1\n    1 + 2\n    var good int = 3\n  }\n  func After() {\n    var y int = 4\n  }\n}")
	f, bag2 := parseSrc(t, "recovery2", "graph G {\n  func F() {\n    var x: int = 1\n    1 + 2\n    var good int = 3\n  }\n  func After() {\n    var y int = 4\n  }\n}")
	_ = bag
	if len(f.Graph.Body) != 2 {
		t.Fatalf("graph body=%d, want 2 (After must survive recovery)", len(f.Graph.Body))
	}
	after := f.Graph.Body[1].(*ast.FuncDecl)
	if after.Name != "After" || len(after.Body.Stmts) != 1 {
		t.Fatalf("after=%+v stmts=%v", after.Name, after.Body.Stmts)
	}
	if n := len(bag2.Items()); n > 8 {
		t.Fatalf("recovery cascaded: %d diagnostics, want <= 8: %+v", n, bag2.Items())
	}
}

func TestParseInvalidPrograms(t *testing.T) {
	cases := map[string]string{
		"lib_import_missing_alias": "import \"List.fcc\"\ngraph G {\n}",
		"func_missing_params":      "graph G {\n  func F {\n  }\n}",
		"bare_expr_stmt":           "graph G {\n  func F() {\n    1 + 2\n  }\n}",
		"unterminated_string":      "graph G {\n  func F() {\n    var s string = \"abc\n  }\n}",
		"params_trailing_comma":    "graph G {\n  func F(a int,) {\n  }\n}\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) { mustFail(t, name, src) })
	}
}
