package compiler

import "craftland/compiler/internal/alloc"
import "craftland/compiler/internal/carrier"
import "craftland/compiler/internal/syntax"

import "testing"

func TestStableSymbolIDsIndependentOfFileOrderAndAdditions(t *testing.T) {
	mkFile := func(path string, decls ...syntax.Decl) *syntax.FileIndex {
		return &syntax.FileIndex{Path: path, Decls: decls}
	}
	baseDecls := func() []*syntax.FileIndex {
		return []*syntax.FileIndex{
			mkFile("A.fcc",
				syntax.Decl{Kind: "component", Name: "Widget", Members: []syntax.Member{{Kind: "field", Name: "Value", TypeText: "int"}}},
				syntax.Decl{Kind: "enum", Name: "Mode", ElementType: "int", Members: []syntax.Member{{Kind: "enum-member", Name: "On"}}},
				syntax.Decl{Kind: "event", Name: "Ping", Params: []syntax.Param{{Name: "v", Type: "int"}}},
			),
			mkFile("B.fcg", syntax.Decl{Kind: "graph", Name: "Game", IsStatic: true}),
		}
	}
	mkIndex := func(files []*syntax.FileIndex) *ProjectIndex {
		idx := &ProjectIndex{Files: map[string]*syntax.FileIndex{}}
		for _, fi := range files {
			idx.Files[fi.Path] = fi
			idx.Order = append(idx.Order, fi.Path)
		}
		return idx
	}
	a := alloc.Allocate(allocIndexOf(mkIndex(baseDecls())), 100017)
	reordered := baseDecls()
	reordered[0], reordered[1] = reordered[1], reordered[0]
	b := alloc.Allocate(allocIndexOf(mkIndex(reordered)), 100017)
	extra := append(baseDecls(), mkFile("Z.fcc",
		syntax.Decl{Kind: "type", Name: "Added"},
		syntax.Decl{Kind: "component", Name: "Other", Members: []syntax.Member{{Kind: "field", Name: "X", TypeText: "int"}}},
	))
	c := alloc.Allocate(allocIndexOf(mkIndex(extra)), 100017)
	if a.SeedEff != 100017 {
		t.Fatalf("seedEff = %d", a.SeedEff)
	}
	for _, want := range []*alloc.Allocator{b, c} {
		for name, id := range a.Types {
			if want.Types[name] != id {
				t.Fatalf("type %s changed: %d vs %d", name, id, want.Types[name])
			}
		}
		for name, id := range a.Props {
			if want.Props[name] != id {
				t.Fatalf("prop %s changed: %d vs %d", name, id, want.Props[name])
			}
		}
		for name, id := range a.Events {
			if want.Events[name] != id {
				t.Fatalf("event %s changed: %d vs %d", name, id, want.Events[name])
			}
		}
	}
	if c.Types["Added"] == 0 || c.Props["Other.X"] == 0 {
		t.Fatalf("added symbols were not allocated: %v %v", c.Types, c.Props)
	}

	// Derived/runtime type IDs use the same stable namespace and do not
	// depend on unrelated symbol allocation.
	da := alloc.Allocate(allocIndexOf(mkIndex(baseDecls())), 100017)
	dc := alloc.Allocate(allocIndexOf(mkIndex(extra)), 100017)
	keyA := `List["int"]`
	keyB := "runtime:thisEntity"
	if da.InternType(keyA, "List", []uint64{carrier.PinInt}) != dc.InternType(keyA, "List", []uint64{carrier.PinInt}) {
		t.Fatal("derived ID changed after adding an unrelated symbol")
	}
	if da.InternType(keyB, "entity", nil) != dc.InternType(keyB, "entity", nil) {
		t.Fatal("runtime ID changed after adding an unrelated symbol")
	}

	// A different seed is a different generation and must not reuse IDs.
	seeded := alloc.Allocate(allocIndexOf(mkIndex(baseDecls())), 500000)
	for name, id := range a.Types {
		if seeded.Types[name] == id {
			t.Fatalf("seed change reused type ID for %s: %d", name, id)
		}
	}
}

func TestStableIDCollisionProbeReservedAndExhaustion(t *testing.T) {
	// With a 2-ID span, reserve the salt-0 candidate so the allocator must
	// deterministically probe salt 1; exhausting the span fails closed.
	minID := alloc.StableMaxID - 1
	a := alloc.NewAllocator(alloc.StableMaxID - 2)
	first := minID + alloc.StableHash("type", "Alpha", 0)%2
	a.Reserve(first)
	got := a.StableID("type", "Alpha")
	if got == 0 || got == first || got <= a.SeedEff {
		t.Fatalf("probing reserved id = %d (reserved %d)", got, first)
	}
	var want uint64
	for salt := uint64(1); ; salt++ {
		if candidate := minID + alloc.StableHash("type", "Alpha", salt)%2; candidate != first {
			want = candidate
			break
		}
	}
	if got != want {
		t.Fatalf("probed id = %d, want first unreserved salted candidate %d", got, want)
	}
	a.Types["Alpha"] = got
	if a.Exceeded {
		t.Fatal("unexpected exhaustion after first allocation")
	}
	if second := a.StableID("type", "Beta"); second != 0 || !a.Exceeded {
		t.Fatalf("exhausted allocator returned %d exceeded=%v, want fail-closed", second, a.Exceeded)
	}

	// Too-small or overflowing seed ranges fail closed without looping.
	b := alloc.NewAllocator(alloc.StableMaxID)
	if id := b.StableID("type", "Overflow"); id != 0 || !b.Exceeded {
		t.Fatalf("overflowing seed returned %d exceeded=%v", id, b.Exceeded)
	}
}
