package syntax

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
	"craftland/compiler-v2/internal/source"
)

func readFixture(t *testing.T, name string) source.File {
	t.Helper()
	// Tests run from the package dir; walk up to module root.
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "synthetic", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	fs := &source.FileSet{}
	id := fs.Add(name, b)
	f, _ := fs.Get(id)
	return f
}

func TestParseMiniGraph(t *testing.T) {
	f := readFixture(t, "mini_graph.fcg")
	file, diags := Parse(f)
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if file == nil {
		t.Fatal("nil file")
	}
	if len(file.Imports) != 1 {
		t.Fatalf("imports=%d want 1", len(file.Imports))
	}
	if file.Imports[0].Alias != "StdLibrary" {
		t.Fatalf("alias=%q want StdLibrary", file.Imports[0].Alias)
	}
	if len(file.Decls) != 1 {
		t.Fatalf("decls=%d want 1", len(file.Decls))
	}
	g, ok := file.Decls[0].(*ir.GraphDecl)
	if !ok {
		t.Fatalf("decl type=%T want *ir.GraphDecl", file.Decls[0])
	}
	if g.Name != "Lib" || !g.Static {
		t.Fatalf("graph name=%q static=%v", g.Name, g.Static)
	}
	if len(g.Members) != 3 {
		t.Fatalf("members=%d want 3 (field + 2 funcs)", len(g.Members))
	}
}

func TestParseDeterministic(t *testing.T) {
	f := readFixture(t, "mini_graph.fcg")
	_, d1 := Parse(f)
	file1, _ := Parse(f)
	_, d2 := Parse(f)
	file2, _ := Parse(f)
	if len(d1) != 0 || len(d2) != 0 {
		t.Fatalf("unexpected diags: %v %v", d1, d2)
	}
	dump1 := ir.Dump(file1)
	dump2 := ir.Dump(file2)
	if dump1 != dump2 {
		t.Fatalf("parse not deterministic:\n%s\n---\n%s", dump1, dump2)
	}
}

func TestParseUnknownTopLevelFailsClosed(t *testing.T) {
	f := readFixture(t, "unknown_top_level.fcg")
	_, diags := Parse(f)
	if !diags.HasError() {
		t.Fatal("expected error diagnostics")
	}
	found := false
	for _, d := range diags {
		if d.Code == diag.CodeUnsupported {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected unsupported diagnostic, got: %v", diags)
	}
}

func TestParseErrorHasPosition(t *testing.T) {
	fs := &source.FileSet{}
	id := fs.Add("bad.fcg", []byte("graph {\n"))
	file, _ := fs.Get(id)
	_, diags := Parse(file)
	if !diags.HasError() {
		t.Fatal("expected parse error")
	}
	if diags[0].Pos.Line == 0 {
		t.Fatalf("expected line number, got: %+v", diags[0])
	}
}
