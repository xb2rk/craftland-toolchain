package sema

import (
	"testing"

	"craftland/compiler/internal/frontend/ast"
)

// TestDeclOfIndex pins the declOf index: before
// the index is built declOf falls back to the linear scan;
// after buildDeclIndex, lookups are map hits preserving the
// scan's first-match-wins semantics for duplicate IDs.
func TestDeclOfIndex(t *testing.T) {
	id1 := SymbolID{Module: Module{Origin: OriginProject, Path: "m.fcg"}, Kind: KindGraph, Name: "G"}
	id2 := SymbolID{Module: Module{Origin: OriginProject, Path: "h.fcc"}, Kind: KindEnum, Name: "E"}
	d1 := &ast.GraphDecl{Name: "G"}
	d2 := &ast.GraphDecl{Name: "G-duplicate"}
	d3 := &ast.EnumDecl{Name: ast.DomainType{Type: ast.TypeRef{Name: "E"}}}
	r := &Registry{symbols: []Symbol{
		{ID: id1, Decl: d1},
		{ID: id1, Decl: d2},
		{ID: id2, Decl: d3},
	}}
	if got := r.declOf(id1); got != ast.Node(d1) {
		t.Fatalf("pre-index declOf(id1) = %v, want first duplicate", got)
	}
	r.buildDeclIndex()
	if got := r.declOf(id1); got != ast.Node(d1) {
		t.Errorf("indexed declOf(id1) = %v, want first duplicate (first wins)", got)
	}
	if got := r.declOf(id2); got != ast.Node(d3) {
		t.Errorf("indexed declOf(id2) = %v, want enum decl", got)
	}
	missing := SymbolID{Module: Module{Origin: OriginProject, Path: "x.fcc"}, Kind: KindType, Name: "Nope"}
	if got := r.declOf(missing); got != nil {
		t.Errorf("indexed declOf(missing) = %v, want nil", got)
	}
}
