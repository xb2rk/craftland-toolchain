package alloc_test

import (
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/syntax"
)

func testIndex() alloc.Index {
	return alloc.Index{
		Files: map[string]*syntax.FileIndex{
			"A.fcg": {Path: "A.fcg", Decls: []syntax.Decl{
				{Kind: "type", Name: "T1"},
				{Kind: "component", Name: "C1", Members: []syntax.Member{{Kind: "field", Name: "F1"}}},
				{Kind: "event", Name: "E1"},
			}},
			"B.fcg": {Path: "B.fcg", Decls: []syntax.Decl{
				{Kind: "enum", Name: "En1"},
			}},
		},
		Order: []string{"A.fcg", "B.fcg"},
	}
}

func TestAllocateDeterministic(t *testing.T) {
	a := alloc.Allocate(testIndex(), 100017)
	b := alloc.Allocate(testIndex(), 100017)
	for name, id := range a.Types {
		if id <= a.SeedEff {
			t.Errorf("type %s id %d not above seed %d", name, id, a.SeedEff)
		}
		if b.Types[name] != id {
			t.Errorf("type %s id unstable: %d vs %d", name, id, b.Types[name])
		}
	}
	if a.Types["T1"] == 0 || a.Types["C1"] == 0 || a.Types["En1"] == 0 {
		t.Fatalf("missing type allocations: %v", a.Types)
	}
	if a.Props["C1.F1"] == 0 {
		t.Fatalf("missing prop allocation: %v", a.Props)
	}
	if a.Events["E1"] == 0 {
		t.Fatalf("missing event allocation: %v", a.Events)
	}
	if len(a.Order) == 0 {
		t.Fatal("allocation trace empty")
	}
}

func TestInternTypeFreezeRecordsMissing(t *testing.T) {
	a := alloc.NewAllocator(100000)
	id := a.InternType("derived", "List", []uint64{3})
	if id == 0 {
		t.Fatal("intern before freeze returned 0")
	}
	if again := a.InternType("derived", "List", []uint64{3}); again != id {
		t.Fatalf("intern not stable: %d vs %d", id, again)
	}
	a.FreezeTypes()
	if miss := a.InternType("late", "List", nil); miss != 0 {
		t.Fatalf("intern after freeze = %d, want 0", miss)
	}
	if !a.MissingTypes()["late"] {
		t.Fatalf("missing key not recorded: %v", a.MissingTypes())
	}
}

func TestRestoreRollbackDerived(t *testing.T) {
	a := alloc.NewAllocator(100000)
	ins, ok := a.RestoreDerived(alloc.DerivedType{ID: 200001, Key: "k1", Kind: "List", Parts: []uint64{3}})
	if !ins || !ok {
		t.Fatalf("restore = (%v, %v), want (true, true)", ins, ok)
	}
	ins, ok = a.RestoreDerived(alloc.DerivedType{ID: 200001, Key: "k2", Kind: "List"})
	if ins || ok {
		t.Fatalf("conflicting restore = (%v, %v), want (false, false)", ins, ok)
	}
	a.RollbackDerived("k1")
	if _, present := a.DerivedTable()["k1"]; present {
		t.Fatal("rollback left entry behind")
	}
	badIns, badOK := a.RestoreDerived(alloc.DerivedType{ID: 42, Key: "bad", Kind: "List"})
	if badIns || badOK {
		t.Fatalf("below-seed restore accepted: (%v, %v)", badIns, badOK)
	}
}

func TestSetElementWitnesses(t *testing.T) {
	a := alloc.NewAllocator(100000)
	err := a.SetElementWitnesses(map[string]alloc.EnumValue{
		"T.A": {Name: "A", LocalType: 7},
		"T.B": {Name: "B", LocalType: 7},
	})
	if err != nil {
		t.Fatalf("consistent witnesses rejected: %v", err)
	}
	if a.ElementStorage("T") != 7 {
		t.Fatalf("storage = %d, want 7", a.ElementStorage("T"))
	}
	err = a.SetElementWitnesses(map[string]alloc.EnumValue{
		"T.A": {Name: "A", LocalType: 7},
		"T.B": {Name: "B", LocalType: 9},
	})
	if err == nil {
		t.Fatal("conflicting storage accepted, want error")
	}
}
