package ir_test

import (
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
)

// TestAllHeaderKinds pins the complete header-kind list: every
// stage's handler table is proven exhaustive against this list
// (Phase 8R Inc3). Adding a kind means extending this list AND
// every stage table in the same commit, or the stage tests and
// archguard go red.
func TestAllHeaderKinds(t *testing.T) {
	kinds := ir.AllHeaderKinds()
	if len(kinds) != 9 {
		t.Fatalf("AllHeaderKinds = %d kinds, want 9", len(kinds))
	}
	seen := map[ir.HeaderKind]bool{}
	for i, k := range kinds {
		if k == 0 {
			t.Fatalf("kind[%d] is zero (unset envelope value)", i)
		}
		if seen[k] {
			t.Fatalf("kind %d listed twice", k)
		}
		seen[k] = true
	}
	for _, want := range []ir.HeaderKind{
		ir.HeaderTuple, ir.HeaderComponent, ir.HeaderEnum, ir.HeaderDefine,
		ir.HeaderFuncPoint, ir.HeaderFunc, ir.HeaderEvent,
		ir.HeaderDeclareGraph, ir.HeaderAlias,
	} {
		if !seen[want] {
			t.Errorf("AllHeaderKinds missing %d", want)
		}
	}
}

// TestHeaderEnvelopeIDsAreDialectID pins the Phase 8R Inc3
// conversion: header/graph/event envelope IDs are domain IDs
// (dialect.ID), converted to uint64 only at the wire boundary.
func TestHeaderEnvelopeIDsAreDialectID(t *testing.T) {
	var id dialect.ID = 424242
	h := ir.HeaderDecl{SymbolID: id, HasSymbol: true}
	if h.SymbolID != id {
		t.Errorf("HeaderDecl.SymbolID = %v, want %v", h.SymbolID, id)
	}
	g := ir.Graph{SymbolID: id, HasSymbol: true}
	if g.SymbolID != id {
		t.Errorf("Graph.SymbolID = %v, want %v", g.SymbolID, id)
	}
	ev := ir.EventListener{EventID: id, HasEventID: true}
	if ev.EventID != id {
		t.Errorf("EventListener.EventID = %v, want %v", ev.EventID, id)
	}
}
