package compiler

import (
	"testing"

	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/loader"
)

func TestBindAssemblyGenericsBindsErasedFamilies(t *testing.T) {
	ids := bind.Bindings{}
	if err := emit.BindAssemblyGenerics(map[string]*wire.Msg{}, ids, &loader.BuiltinSymbol{}); err != nil {
		t.Fatal(err)
	}
	const listKey = `struct:List["object"]`
	const mapKey = `struct:Map["object","object"]`
	if got := ids[bind.TypeSpace][bind.AssemblyGenericFamily["List"]]; got != listKey {
		t.Fatalf("List family binding = %q, want %q", got, listKey)
	}
	if got := ids[bind.TypeSpace][bind.AssemblyGenericFamily["Map"]]; got != mapKey {
		t.Fatalf("Map family binding = %q, want %q", got, mapKey)
	}
}
