package sema

import (
	"testing"

	"craftland/compiler/internal/dialect"
)

// TestDeclInfoEnumFacts pins the Build-time enum rows:
// base handle, [element T] target classification, and the
// [accept T] type list are precomputed, not re-derived.
func TestDeclInfoEnumFacts(t *testing.T) {
	reg, _ := enumRegistry(t)
	byName := func(name string) SymbolID {
		for _, e := range reg.Entries(KindEnum, name) {
			return e.Symbol.ID
		}
		t.Fatalf("enum %s not indexed", name)
		return SymbolID{}
	}

	vfx, ok := reg.infoOf(byName("VFXType"))
	if !ok || !vfx.HasEnumBase {
		t.Fatalf("VFXType info = %+v/%v", vfx, ok)
	}
	if f := reg.FactsOf(vfx.EnumBase); !f.ExactOK || f.ExactCarrier != dialect.BuiltinInt {
		t.Errorf("VFXType base facts = %+v, want int", f)
	}
	if !vfx.EnumElementType.Valid() || vfx.EnumElementIsDefine {
		t.Errorf("VFXType element = %+v, want [element int] non-define", vfx)
	}

	mood, ok := reg.infoOf(byName("Mood"))
	if !ok || !mood.HasEnumBase {
		t.Fatalf("Mood info = %+v/%v", mood, ok)
	}
	if f := reg.FactsOf(mood.EnumBase); !f.ExactOK || f.ExactCarrier != dialect.BuiltinString {
		t.Errorf("Mood base facts = %+v, want string", f)
	}
}
