package validate

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/backend/ob56"
	"craftland/compiler-v2/internal/lowering"
	"craftland/compiler-v2/internal/model"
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
	out, diags := ob56.NewEmitter(model.SyntheticOB56Registry{}).Emit(prog)
	if diags.HasError() {
		t.Fatalf("emit: %v", diags)
	}
	return out
}

func TestValidateAcceptsValidOutput(t *testing.T) {
	artifact := emitMini(t)
	v := New(model.SyntheticOB56Registry{})
	diags := v.Validate(artifact, model.SchemaProgram)
	if diags.HasError() {
		t.Fatalf("expected valid, got: %v", diags)
	}
}

func TestValidateRejectsCorruptedBytes(t *testing.T) {
	artifact := emitMini(t)
	// Flip bytes to corrupt the payload (keep non-empty).
	corrupted := append([]byte{}, artifact...)
	for i := range corrupted {
		corrupted[i] ^= 0xFF
	}
	v := New(model.SyntheticOB56Registry{})
	diags := v.Validate(corrupted, model.SchemaProgram)
	if !diags.HasError() {
		t.Fatal("expected error for corrupted bytes")
	}
}

func TestValidateRejectsUnknownSchema(t *testing.T) {
	v := New(model.SyntheticOB56Registry{})
	diags := v.Validate([]byte{0x00}, "NoSuchSchema")
	if !diags.HasError() {
		t.Fatal("expected error for unknown schema")
	}
}

func TestValidateRejectsTruncated(t *testing.T) {
	artifact := emitMini(t)
	if len(artifact) < 4 {
		t.Fatal("artifact too small")
	}
	truncated := artifact[:len(artifact)/2]
	v := New(model.SyntheticOB56Registry{})
	diags := v.Validate(truncated, model.SchemaProgram)
	if !diags.HasError() {
		t.Fatal("expected error for truncated bytes")
	}
}
