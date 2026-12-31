package session

import (
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
)

// TestManifestInputElementEnumNumericKeyCollision pins the
// manifest element-enum key join: stock numeric IDs are not
// globally unique (mirror: VFXType and EffectType both carry
// ID 29), so the reverse ByNumber map loses one of them to
// the overwrite. The join must walk the forward Joined map
// so both enums numeric-key (digapet manifest: stock key
// "29" for VFXType values, candidate previously fell back
// to the name key "VFXType").
func TestManifestInputElementEnumNumericKeyCollision(t *testing.T) {
	bag := &contract.Bag{}
	bf := parser.ParseFile(source.File{ID: 1, Path: "Lib.fcc", Bytes: []byte(`
[element string]
enum VFXType {
    Thunder
}
[element int]
enum EffectType {
    Ammo
}
`)}, bag)
	if bf == nil || bag.HasErrors() {
		t.Fatalf("parse: %v", bag.Items())
	}
	reg := sema.Build(nil, []*ast.File{bf}, nil, nil)
	symByName := map[string]sema.SymbolID{}
	for _, s := range reg.Symbols() {
		if s.ID.Kind == sema.KindEnum {
			symByName[s.ID.Name] = s.ID
		}
	}
	vfx, ok1 := symByName["VFXType"]
	eff, ok2 := symByName["EffectType"]
	if !ok1 || !ok2 {
		t.Fatalf("enum symbols = %v, want VFXType+EffectType", symByName)
	}
	// Mirror collision: both join to 29; the reverse map
	// kept only the last writer (EffectType).
	tables := assembly.SymbolTables{
		ByNumber: map[dialect.ID]sema.SymbolID{29: eff},
		Joined:   map[sema.SymbolID]dialect.ID{vfx: 29, eff: 29},
		Wire:     map[sema.SymbolID]dialect.ID{vfx: 29, eff: 29},
	}
	rec := sema.NewElementEnumRecorder()
	rec.Record(sema.ElementEnumRequest{Type: "VFXType", Member: "Thunder", Library: "Lib.fcc"})
	resolved := map[string]sema.ElementEnumValue{
		"VFXType.Thunder": {Name: "Thunder", Str: "WS_THUNDER", IsString: true},
	}
	in := manifestInput(reg, tables, rec, resolved)
	if in.ElementEnumValueIDs == nil {
		t.Fatalf("no element enum IDs emitted")
	}
	if _, ok := in.ElementEnumValueIDs["29"]; !ok {
		t.Errorf("keys = %v, want numeric \"29\" (stock shape)", in.ElementEnumValueIDs)
	}
	if _, ok := in.ElementEnumValueIDs["VFXType"]; ok {
		t.Errorf("keys = %v, name key must not appear when joined ID exists", in.ElementEnumValueIDs)
	}
}
