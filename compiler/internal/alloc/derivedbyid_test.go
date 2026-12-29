package alloc

import (
	"testing"

	"craftland/compiler/internal/dialect"
)

// TestDerivedByID pins the by-ID derived lookup (Inc3-perf):
// hit returns the interned shape, miss reports false, and an
// InternType after a lookup invalidates the cached index.
func TestDerivedByID(t *testing.T) {
	a := New(uint64(dialect.IDFloor), nil)
	id := a.InternType("list:int", DerivedList, []uint64{3})
	if id == 0 {
		t.Fatal("InternType returned 0")
	}
	dt, ok := a.DerivedByID(id.Uint64())
	if !ok {
		t.Fatalf("DerivedByID(%d) miss after intern", id)
	}
	if dt.Key != "list:int" || dt.Kind != "List" || len(dt.Parts) != 1 || dt.Parts[0] != 3 {
		t.Errorf("DerivedByID = %+v, want List<int> parts [3]", dt)
	}
	if _, ok := a.DerivedByID(999999999); ok {
		t.Error("DerivedByID(999999999) hit, want miss")
	}
	// Invalidation: intern after the index was built.
	id2 := a.InternType("map:int,string", DerivedMap, []uint64{3, 5})
	dt2, ok := a.DerivedByID(id2.Uint64())
	if !ok || dt2.Kind != "Map" || len(dt2.Parts) != 2 {
		t.Errorf("DerivedByID after second intern = %+v,%v, want Map parts [3 5]", dt2, ok)
	}
	// The full-table view stays consistent with by-ID hits.
	for _, want := range a.DerivedTypes() {
		got, ok := a.DerivedByID(want.ID)
		if !ok || got.Key != want.Key || got.Kind != want.Kind {
			t.Errorf("DerivedTypes entry %+v not found by ID (got %+v,%v)", want, got, ok)
		}
	}
}
