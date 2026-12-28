package toolchain

import (
	"testing"

	"craftland/compiler-v2.5/internal/dialect"
)

func TestNewGeneration_Deterministic(t *testing.T) {
	desc := &dialect.Descriptor{Name: "x", Opcodes: []dialect.OpcodeSpec{{Name: "Op", Code: 7}}}
	g1 := NewGeneration("g1", desc)
	g2 := NewGeneration("g1", desc)
	g3 := NewGeneration("g2", desc)
	if g1.Digest != g2.Digest {
		t.Fatalf("same inputs must produce same digest")
	}
	if g1.Digest == g3.Digest {
		t.Fatalf("different generation id should change digest")
	}
	if g1.Descriptor == nil {
		t.Fatalf("descriptor missing")
	}
}
