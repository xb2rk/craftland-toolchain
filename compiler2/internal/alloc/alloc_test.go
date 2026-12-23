package alloc

import "testing"

func TestStableIDDeterministicAndInRange(t *testing.T) {
	a := New(100000, nil)
	id1 := a.StableID("type", "Player")
	id2 := a.StableID("type", "Player")
	if id1 == 0 || id1 != id2 {
		t.Fatalf("unstable: %d vs %d", id1, id2)
	}
	if id1 <= 100000 || id1 > StableMaxID {
		t.Fatalf("id %d outside [seedEff+1, max]", id1)
	}
	b := New(100000, nil)
	if got := b.StableID("type", "Player"); got != id1 {
		t.Fatalf("fresh allocator disagrees: %d vs %d (order-independent insertion required)", got, id1)
	}
}

func TestStableIDAvoidsReservedAndCollisions(t *testing.T) {
	probe := New(100000, nil)
	want := probe.StableID("type", "Player")
	reserved := map[uint64]bool{want: true}
	a := New(100000, reserved)
	got := a.StableID("type", "Player")
	if got == want || got == 0 {
		t.Fatalf("reserved id %d not avoided (got %d)", want, got)
	}
	// No two keys share an ID.
	seen := map[uint64]string{}
	for _, key := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "Player"} {
		id := a.StableID("type", key)
		if prev, dup := seen[id]; dup {
			t.Fatalf("id collision %d for %q and %q", id, prev, key)
		}
		seen[id] = key
	}
}

func TestSeedEffShiftsRange(t *testing.T) {
	lo := New(100000, nil).StableID("type", "Player")
	hi := New(200000, nil).StableID("type", "Player")
	if !(lo > 100000 && hi > 200000) {
		t.Fatalf("seed floors not respected: %d %d", lo, hi)
	}
}

func TestFreezeMakesMissesFailClosed(t *testing.T) {
	a := New(100000, nil)
	_ = a.StableID("type", "Known")
	a.Freeze()
	if id := a.StableID("type", "Known"); id == 0 {
		t.Fatal("known key must survive freeze")
	}
	if id := a.StableID("type", "NewAfterFreeze"); id != 0 {
		t.Fatalf("post-freeze allocation returned %d, want 0 (fail-closed)", id)
	}
	missing := a.Missing()
	if len(missing) != 1 {
		t.Fatalf("missing = %v, want the one post-freeze key", missing)
	}
	if id := a.InternDerived("struct:List<int>", "struct", []uint64{3}); id != 0 {
		t.Fatalf("post-freeze derived returned %d", id)
	}
	if len(a.Missing()) != 2 {
		t.Fatalf("missing after derived = %v", a.Missing())
	}
}

func TestInternDerivedStableByKey(t *testing.T) {
	a := New(100000, nil)
	id1 := a.InternDerived("struct:List<int>", "struct", []uint64{3})
	id2 := a.InternDerived("struct:List<int>", "struct", []uint64{3})
	if id1 == 0 || id1 != id2 {
		t.Fatalf("derived unstable: %d %d", id1, id2)
	}
	d, ok := a.DerivedLookup("struct:List<int>")
	if !ok || d.ID != id1 || d.Kind != "struct" {
		t.Fatalf("derived lookup = %+v,%v", d, ok)
	}
	other := a.InternDerived("struct:List<string>", "struct", []uint64{5})
	if other == id1 {
		t.Fatal("distinct derived keys must not share an ID")
	}
}

func TestExceededWhenSeedBeyondMax(t *testing.T) {
	a := New(StableMaxID, nil) // minID = max+1: range exhausted
	if id := a.StableID("type", "X"); id != 0 || !a.Exceeded {
		t.Fatalf("id=%d exceeded=%v, want fail-closed", id, a.Exceeded)
	}
}
