package validate

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/backend/ob56"
	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/lowering"
	"craftland/compiler-v2/internal/sema"
	"craftland/compiler-v2/internal/source"
	"craftland/compiler-v2/internal/syntax"
)

func emitMini(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "synthetic", "mini_graph.fcg"))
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
	if _, diags := sema.Resolve(file); diags.HasError() {
		t.Fatalf("resolve: %v", diags)
	}
	prog, diags := lowering.Lower(file)
	if diags.HasError() {
		t.Fatalf("lower: %v", diags)
	}
	out, diags := ob56.NewEmitter(compwire.StockOB56Schema()).Emit(prog)
	if diags.HasError() {
		t.Fatalf("emit: %v", diags)
	}
	return out
}

func TestValidateAcceptsValidOutput(t *testing.T) {
	artifact := emitMini(t)
	diags := ValidateGraphBytes(artifact, compwire.StockOB56Schema())
	if diags.HasError() {
		t.Fatalf("expected valid, got: %v", diags)
	}
}

func TestValidateRejectsCorruptedBytes(t *testing.T) {
	artifact := emitMini(t)
	corrupted := append([]byte{}, artifact...)
	for i := range corrupted {
		corrupted[i] ^= 0xFF
	}
	diags := ValidateGraphBytes(corrupted, compwire.StockOB56Schema())
	if !diags.HasError() {
		t.Fatal("expected error for corrupted bytes")
	}
}

func TestValidateRejectsTruncated(t *testing.T) {
	artifact := emitMini(t)
	if len(artifact) < 4 {
		t.Fatal("artifact too small")
	}
	diags := ValidateGraphBytes(artifact[:len(artifact)/2], compwire.StockOB56Schema())
	if !diags.HasError() {
		t.Fatal("expected error for truncated bytes")
	}
}
