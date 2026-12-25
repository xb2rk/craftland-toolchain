package sema

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/ir"
	"craftland/compiler-v2/internal/source"
	"craftland/compiler-v2/internal/syntax"
)

func TestResolveGoldenMiniGraph(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "synthetic", "mini_graph.fcg"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", "mini_graph.resolve.golden"))
	if err != nil {
		t.Fatal(err)
	}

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

	got := ir.Dump(file)
	if got != string(want) {
		t.Fatalf("golden mismatch\n--- got ---\n%s\n--- want ---\n%s", got, string(want))
	}
}
