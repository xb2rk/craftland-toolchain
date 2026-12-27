package parser

import (
	"testing"

	"craftland/compiler-v2/ast"
)

// V1 loop operands begin with the iterator variables' declaration
// spans (control.go Vars), so the parser must retain ident spans for
// both range variables and the index-for induction variable.
func TestParseForStmtKeepsVarSpans(t *testing.T) {
	src := "graph G {\n  func Run(m Map<string, int>) {\n    for k, v in m {\n    }\n    for i = 0, 3, 1 {\n    }\n  }\n}\n"
	f, diags := Parse([]byte(src), 1)
	if len(diags) != 0 {
		t.Fatalf("parse: %+v", diags)
	}
	g, ok := f.Decls[0].(*ast.GraphDecl)
	if !ok || len(g.Decls) != 1 {
		t.Fatalf("graph decl = %T decls=%d", f.Decls[0], len(g.Decls))
	}
	fn, ok := g.Decls[0].(*ast.FuncDecl)
	if !ok || len(fn.Body.Stmts) != 2 {
		t.Fatalf("func body = %+v", fn.Body)
	}
	rangeFor, ok := fn.Body.Stmts[0].(*ast.ForStmt)
	if !ok {
		t.Fatalf("stmt0 = %T, want ForStmt", fn.Body.Stmts[0])
	}
	if rangeFor.KeySpan.Start == 0 && rangeFor.KeySpan.End == 0 {
		t.Fatal("range key span empty")
	}
	if rangeFor.ValueSpan.Start == 0 && rangeFor.ValueSpan.End == 0 {
		t.Fatal("range value span empty")
	}
	if !(rangeFor.KeySpan.Start < rangeFor.ValueSpan.Start) {
		t.Fatalf("range spans out of order: key=%+v value=%+v", rangeFor.KeySpan, rangeFor.ValueSpan)
	}
	indexFor, ok := fn.Body.Stmts[1].(*ast.ForStmt)
	if !ok {
		t.Fatalf("stmt1 = %T, want ForStmt", fn.Body.Stmts[1])
	}
	if indexFor.KeySpan.Start == 0 && indexFor.KeySpan.End == 0 {
		t.Fatal("index induction var span empty")
	}
	if indexFor.ValueSpan.Start != 0 || indexFor.ValueSpan.End != 0 {
		t.Fatalf("index form unexpectedly carries value span: %+v", indexFor.ValueSpan)
	}
}
