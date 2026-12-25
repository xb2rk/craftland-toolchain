package syntax

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/ir"
	"craftland/compiler-v2/internal/source"
)

func TestParseGoldenMiniGraph(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "synthetic", "mini_graph.fcg"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", "mini_graph.parse.golden"))
	if err != nil {
		t.Fatal(err)
	}

	fs := &source.FileSet{}
	id := fs.Add("mini_graph.fcg", b)
	f, _ := fs.Get(id)
	file, diags := Parse(f)
	if diags.HasError() {
		t.Fatalf("parse: %v", diags)
	}

	got := ir.Dump(file)
	if got != string(want) {
		t.Fatalf("golden mismatch\n--- got ---\n%s\n--- want ---\n%s", got, string(want))
	}
}
