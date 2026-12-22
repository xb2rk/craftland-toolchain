package compiler

import (
	"testing"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
)

func TestBindAssemblyGenericsBindsErasedFamilies(t *testing.T) {
	ids := bindings{}
	if err := bindAssemblyGenerics(map[string]*wire.Msg{}, ids, &loader.BuiltinSymbol{}); err != nil {
		t.Fatal(err)
	}
	const listKey = `struct:List["object"]`
	const mapKey = `struct:Map["object","object"]`
	if got := ids[typeSpace][assemblyGenericFamily["List"]]; got != listKey {
		t.Fatalf("List family binding = %q, want %q", got, listKey)
	}
	if got := ids[typeSpace][assemblyGenericFamily["Map"]]; got != mapKey {
		t.Fatalf("Map family binding = %q, want %q", got, mapKey)
	}
}
