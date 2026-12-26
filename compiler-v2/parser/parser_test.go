package parser

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func parseFixture(t *testing.T, rel string) (*ast.File, []contract.Diagnostic) {
	t.Helper()
	path := filepath.Join(repoRoot(t), "compiler-v2", "testdata", filepath.FromSlash(rel))
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return Parse(src, 1)
}

func declKinds(decls []ast.Decl) []ast.DeclKind {
	out := make([]ast.DeclKind, 0, len(decls))
	for _, d := range decls {
		switch d.(type) {
		case *ast.ImportDecl:
			out = append(out, ast.DeclImport)
		case *ast.EnumDecl:
			out = append(out, ast.DeclEnum)
		case *ast.DefineDecl:
			out = append(out, ast.DeclDefine)
		case *ast.FuncDecl:
			out = append(out, ast.DeclFunc)
		case *ast.EventDecl:
			out = append(out, ast.DeclEvent)
		case *ast.GraphDecl:
			out = append(out, ast.DeclGraph)
		case *ast.FieldDecl:
			out = append(out, ast.DeclField)
		}
	}
	return out
}

func TestParseCoreFixtures(t *testing.T) {
	lib, diags := parseFixture(t, "core/Assets/Lib.fcc")
	if len(diags) != 0 {
		t.Fatalf("Lib.fcc diagnostics: %+v", diags)
	}
	kinds := declKinds(lib.Decls)
	want := []ast.DeclKind{ast.DeclImport, ast.DeclEnum, ast.DeclDefine, ast.DeclFunc, ast.DeclEvent}
	if len(kinds) != len(want) {
		t.Fatalf("Lib.fcc decl kinds = %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("Lib.fcc decl %d = %v, want %v", i, kinds[i], want[i])
		}
	}

	main, diags := parseFixture(t, "core/Assets/Main.fcg")
	if len(diags) != 0 {
		t.Fatalf("Main.fcg diagnostics: %+v", diags)
	}
	var graph *ast.GraphDecl
	for _, d := range main.Decls {
		if g, ok := d.(*ast.GraphDecl); ok {
			graph = g
		}
	}
	if graph == nil || len(graph.Decls) != 4 {
		t.Fatalf("graph not parsed correctly: %+v", graph)
	}
	run, ok := graph.Decls[3].(*ast.FuncDecl)
	if !ok || run.Body == nil || len(run.Body.Stmts) < 10 {
		t.Fatalf("Run body missing statements: %+v", graph.Decls[3])
	}
}

func TestParseEdgeFixtures(t *testing.T) {
	empty, diags := parseFixture(t, "edge/Assets/Empty.fcg")
	if len(diags) != 0 || len(empty.Decls) != 0 {
		t.Fatalf("empty file = decls %d diags %+v", len(empty.Decls), diags)
	}
	edge, diags := parseFixture(t, "edge/Assets/Edge.fcg")
	if len(diags) != 0 {
		t.Fatalf("Edge.fcg diagnostics: %+v", diags)
	}
	g := edge.Decls[1].(*ast.GraphDecl)
	body := g.Decls[0].(*ast.FuncDecl).Body
	small := body.Stmts[0].(*ast.VarStmt).Init
	bin, ok := small.(*ast.BinaryExpr)
	if !ok || bin.Op != ast.BinLt {
		t.Fatalf("'a < b' misparsed as generic: %#v", small)
	}
	comp := body.Stmts[2].(*ast.VarStmt).Init.(*ast.CompositeExpr)
	if comp.Type.Name != "List" || len(comp.Type.Args) != 1 || comp.Type.Args[0].Name != "int" {
		t.Fatalf("composite literal misparsed: %#v", comp)
	}
}

func TestParseRejectsMalformedWithStructuredSpan(t *testing.T) {
	cases := []string{
		"\xEF\xBB\xBFgraph A {}",
		`var s = "unterminated`,
		"graph A { func F( { }",
	}
	for _, src := range cases {
		_, diags := Parse([]byte(src), 9)
		if len(diags) == 0 {
			t.Fatalf("malformed source accepted: %q", src)
		}
		for _, d := range diags {
			if !d.Code.IsKnown() || d.Span.File != 9 || d.Span.Start > d.Span.End {
				t.Fatalf("invalid structured diagnostic: %+v", d)
			}
		}
	}
}

func FuzzParser(f *testing.F) {
	for _, seed := range []string{
		"graph A {}", "var x int = 1\n", "if a < b {}", "List<int>{1,2}",
		"func F(a int) int { return a }", "\"\n\"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		_, _ = Parse([]byte(src), 1)
	})
}
