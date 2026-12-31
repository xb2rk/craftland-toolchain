package policy

import "testing"

func TestAllocateCollisionSetsExceeded(t *testing.T) {
	p := New(100000)
	space, name := SpaceType, "Colliding"
	minID := p.SeedEff + 1
	span := StableMaxID - minID + 1
	k := p.key(space, name)
	for salt := uint64(0); salt < 1024; salt++ {
		id := minID + (stableHash64(space, name, salt) % span)
		p.taken[id] = "other-key"
	}
	if got := p.Allocate(space, name); got != 0 {
		t.Fatalf("Allocate on full collision = %d, want 0", got)
	}
	if !p.Exceeded {
		t.Fatal("collision exhaustion must set Exceeded (fail-closed)")
	}
	_ = k
}

func TestInternDerivedKeepsStructuralKind(t *testing.T) {
	p := New(100000)
	id := p.InternDerived("List", "List<int>")
	if id == 0 {
		t.Fatal("InternDerived returned 0")
	}
	d := p.derived["List\x00List<int>"]
	if d.Kind != "List" {
		t.Fatalf("derived kind = %q, want List", d.Kind)
	}
	if again := p.InternDerived("List", "List<int>"); again != id {
		t.Fatalf("InternDerived not stable: %d != %d", again, id)
	}
}
