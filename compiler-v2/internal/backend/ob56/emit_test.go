package ob56

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/ir"
	"craftland/compiler-v2/internal/lowering"
	"craftland/compiler-v2/internal/model"
	"craftland/compiler-v2/internal/sema"
	"craftland/compiler-v2/internal/source"
	"craftland/compiler-v2/internal/syntax"
)

func loadLowered(t *testing.T, name string) *ir.Program {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "synthetic", name))
	if err != nil {
		t.Fatal(err)
	}
	fs := &source.FileSet{}
	id := fs.Add(name, b)
	f, _ := fs.Get(id)
	file, diags := syntax.Parse(f)
	if diags.HasError() {
		t.Fatalf("parse: %v", diags)
	}
	if _, diags := sema.Resolve(file); diags.HasError() {
		t.Fatalf("resolve: %v", diags)
	}
	prog, diags := lowering.Lower(file)
	if diags.HasError() {
		t.Fatalf("lower: %v", diags)
	}
	return prog
}

func TestEmitMiniGraphDeterministic(t *testing.T) {
	reg := model.SyntheticOB56Registry{}
	em := NewEmitter(reg)

	p1 := loadLowered(t, "mini_graph.fcg")
	b1, d1 := em.Emit(p1)
	if d1.HasError() {
		t.Fatalf("emit: %v", d1)
	}
	if len(b1) == 0 {
		t.Fatal("empty output")
	}

	p2 := loadLowered(t, "mini_graph.fcg")
	b2, d2 := em.Emit(p2)
	if d2.HasError() {
		t.Fatalf("emit: %v", d2)
	}

	if !bytes.Equal(b1, b2) {
		t.Fatalf("emit not deterministic: %d vs %d bytes", len(b1), len(b2))
	}
}

func TestEmitMiniGraphGolden(t *testing.T) {
	reg := model.SyntheticOB56Registry{}
	em := NewEmitter(reg)
	prog := loadLowered(t, "mini_graph.fcg")
	got, diags := em.Emit(prog)
	if diags.HasError() {
		t.Fatalf("emit: %v", diags)
	}

	goldenPath := filepath.Join("..", "..", "..", "testdata", "golden", "mini_graph.ob56.bin")
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden: %v (len got=%d)", err, len(got))
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("golden mismatch: got %d bytes, want %d bytes", len(got), len(want))
	}
}
