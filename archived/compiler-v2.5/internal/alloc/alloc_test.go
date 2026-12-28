package alloc

import (
	"testing"

	"craftland/compiler-v2.5/internal/toolchain"
)

func TestStableIDDeterministicAndReservedSkip(t *testing.T) {
	a := &Allocator{
		SeedEff:  100000,
		Types:    map[string]uint64{},
		Props:    map[string]uint64{},
		Events:   map[string]uint64{},
		reserved: map[uint64]bool{},
		derived:  map[string]DerivedType{},
	}
	id1 := a.StableID("type", "Widget")
	if id1 <= 100000 || id1 > StableMaxID {
		t.Fatalf("id=%d out of range", id1)
	}
	if again := a.StableID("type", "Widget"); again == id1 {
		t.Fatal("second allocation of same key must probe to a different ID (taken)")
	}
	// Reserved IDs are skipped: construct an allocator that reserves id1.
	b := &Allocator{
		SeedEff:  100000,
		Types:    map[string]uint64{},
		Props:    map[string]uint64{},
		Events:   map[string]uint64{},
		reserved: map[uint64]bool{id1: true},
		derived:  map[string]DerivedType{},
	}
	if got := b.StableID("type", "Widget"); got == id1 {
		t.Fatal("reserved ID must be skipped")
	}
}

func TestAllocateEmptyIndex(t *testing.T) {
	gen := toolchain.NewGenerationFromInputs("test", nil, nil, nil)
	a := Allocate(nil, gen)
	if a == nil || a.SeedEff != 100000 {
		t.Fatalf("alloc=%+v", a)
	}
	if id := a.InternType("List[\"int\"]", "List", []uint64{3}); id == 0 {
		t.Fatal("intern returned 0")
	}
	if id := a.InternType("List[\"int\"]", "List", []uint64{3}); id == 0 {
		t.Fatal("intern repeat returned 0")
	}
	if _, ok := a.TypeID("missing"); ok {
		t.Fatal("missing type must not resolve")
	}
}
