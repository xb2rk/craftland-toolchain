package policy

import "testing"

func TestIDPolicyKeyAddressedDeterminism(t *testing.T) {
	a := New(100017)
	b := New(100017)
	if a.SeedEff != 100017 {
		t.Fatalf("seed eff = %d", a.SeedEff)
	}
	ids := []uint64{
		a.Allocate(SpaceType, "Widget"),
		a.Allocate(SpaceType, "Value"),
		a.Allocate(SpaceEvent, "OnPing"),
	}
	for i, id := range ids {
		if id <= a.SeedEff || id > StableMaxID {
			t.Fatalf("id[%d]=%d outside (%d, 2^53-1]", i, id, a.SeedEff)
		}
		if want := []uint64{
			b.Allocate(SpaceType, "Widget"),
			b.Allocate(SpaceType, "Value"),
			b.Allocate(SpaceEvent, "OnPing"),
		}[i]; id != want {
			t.Fatalf("ID not deterministic: %d != %d", id, want)
		}
	}
	if a.Allocate(SpaceType, "Widget") != ids[0] {
		t.Fatal("repeated allocation changed ID")
	}
	// Adding an unrelated symbol never changes existing IDs.
	c := New(100017)
	_ = c.Allocate(SpaceType, "Unrelated")
	if c.Allocate(SpaceType, "Widget") != ids[0] || c.Allocate(SpaceEvent, "OnPing") != ids[2] {
		t.Fatal("reordering/adding unrelated symbol changed existing ID")
	}
	if New(1).SeedEff != AllocFloor {
		t.Fatal("floor not applied")
	}
}

func TestIDPolicyReserveFreezeAndABI(t *testing.T) {
	p := New(100017)
	first := p.Allocate(SpaceType, "A")
	p.Reserve(first + 1)
	if got := p.Allocate(SpaceType, "B"); got == first+1 || got == first {
		t.Fatalf("reserved/colliding slot used: %d", got)
	}
	p.Freeze()
	if got := p.Allocate(SpaceType, "Late"); got != 0 || len(p.MissingTypes()) != 1 {
		t.Fatalf("post-freeze allocation not fail-closed: %d missing=%v", got, p.MissingTypes())
	}
	if l, err := GenericFamily("List"); err != nil || l != 1 {
		t.Fatalf("GenericFamily(List)=%d,%v", l, err)
	}
	if m, err := GenericFamily("Map"); err != nil || m != 216 {
		t.Fatalf("GenericFamily(Map)=%d,%v", m, err)
	}
	if _, err := GenericFamily("Unknown"); err == nil {
		t.Fatal("unknown generic family accepted")
	}
	if ObjectSymbolID != 0 || ObjectGraphID != 1 {
		t.Fatal("object encoding policy changed")
	}
}
