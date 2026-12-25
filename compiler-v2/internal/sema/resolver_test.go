package sema

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
	"craftland/compiler-v2/internal/source"
	"craftland/compiler-v2/internal/syntax"
)

func readFixture(t *testing.T, name string) *ir.File {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "synthetic", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	fs := &source.FileSet{}
	id := fs.Add(name, b)
	f, _ := fs.Get(id)
	file, diags := syntax.Parse(f)
	if diags.HasError() {
		t.Fatalf("parse errors: %v", diags)
	}
	return file
}

func TestResolveMiniGraph(t *testing.T) {
	file := readFixture(t, "mini_graph.fcg")
	res, diags := Resolve(file)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}

	// Graph symbol resolved.
	g := file.Decls[0].(*ir.GraphDecl)
	if !g.Symbol.IsValid() {
		t.Fatal("graph symbol not assigned")
	}

	// Field Count has symbol and int type.
	count := g.Members[0].(*ir.FieldDecl)
	if !count.Symbol.IsValid() {
		t.Fatal("field symbol not assigned")
	}
	if !count.TypeID.IsValid() {
		t.Fatal("field type not resolved")
	}

	// Func GetCount has symbol.
	getCount := g.Members[1].(*ir.FuncDecl)
	if !getCount.Symbol.IsValid() {
		t.Fatal("GetCount symbol not assigned")
	}

	// Return in GetCount resolves `Count` name to the field symbol.
	ret := getCount.Body.Stmts[0].(*ir.ReturnStmt)
	name, ok := ret.Value.(*ir.NameExpr)
	if !ok {
		t.Fatalf("return value=%T want *ir.NameExpr", ret.Value)
	}
	if name.Symbol != count.Symbol {
		t.Fatalf("return name symbol=%d want Count symbol=%d", name.Symbol, count.Symbol)
	}

	// SetCount param v resolved.
	setCount := g.Members[2].(*ir.FuncDecl)
	if len(setCount.Params) != 1 || !setCount.Params[0].Symbol.IsValid() {
		t.Fatalf("param not resolved: %+v", setCount.Params)
	}

	// Sanity: tables are populated (builtins + declared).
	if len(res.Types) < 4 {
		t.Fatalf("types=%d want >=4 builtins", len(res.Types))
	}
	if len(res.Symbols) < 4 {
		t.Fatalf("symbols=%d want >=4", len(res.Symbols))
	}
}

func TestResolveTypeErrorFailsClosed(t *testing.T) {
	file := readFixture(t, "type_error.fcg")
	_, diags := Resolve(file)
	if !diags.HasError() {
		t.Fatal("expected type error")
	}
	found := false
	for _, d := range diags {
		if d.Code == diag.CodeTypeError {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected type_error, got: %v", diags)
	}
}

func TestResolveUnresolvedNameFailsClosed(t *testing.T) {
	file := readFixture(t, "unresolved_name.fcg")
	_, diags := Resolve(file)
	if !diags.HasError() {
		t.Fatal("expected name error")
	}
	found := false
	for _, d := range diags {
		if d.Code == diag.CodeNameError {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected name_error, got: %v", diags)
	}
}

func TestResolveDeterministic(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "synthetic", "mini_graph.fcg"))
	if err != nil {
		t.Fatal(err)
	}

	resolveOnce := func() string {
		fs := &source.FileSet{}
		id := fs.Add("mini_graph.fcg", b)
		f, _ := fs.Get(id)
		file, diags := syntax.Parse(f)
		if diags.HasError() {
			t.Fatalf("parse: %v", diags)
		}
		_, rdiags := Resolve(file)
		if rdiags.HasError() {
			t.Fatalf("resolve: %v", rdiags)
		}
		return ir.Dump(file)
	}

	d1 := resolveOnce()
	d2 := resolveOnce()
	if d1 != d2 {
		t.Fatalf("resolve not deterministic:\n%s\n---\n%s", d1, d2)
	}
}
