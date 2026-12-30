package dialect_test

import (
	"testing"

	"craftland/compiler/internal/dialect"
)

// TestImplicitEnumValuesTable pins the reviewed table shape:
// entry count from the V1 profile extraction and spot values
// verified against stock manifests (Phase 8 C7).
func TestImplicitEnumValuesTable(t *testing.T) {
	m := dialect.ImplicitEnumValues()
	if len(m) != 1325 {
		t.Fatalf("entries = %d, want 1325 (V1 ob56-1.14.0 profile)", len(m))
	}
	if v := m["AIType.Regular"]; !v.IsString && v.Integer != 18 {
		t.Errorf("AIType.Regular = %+v, want integer 18", v)
	}
	if v := m["EffectType.Ammo"]; !v.IsString || v.Str != "VFX_INGAME_WS_WATER_BULLET" {
		t.Errorf("EffectType.Ammo = %+v, want string VFX_INGAME_WS_WATER_BULLET", v)
	}
	// ItemIDType (stock manifest key 34): every lethalrun
	// stock value must be present in the table.
	want := []int64{3, 56, 8, 60, 120, 121, 2, 80, 81, 82, 5, 163, 184, 185, 186}
	have := map[int64]bool{}
	for k, v := range m {
		if len(k) > 11 && k[:11] == "ItemIDType." && !v.IsString {
			have[v.Integer] = true
		}
	}
	for _, w := range want {
		if !have[w] {
			t.Errorf("ItemIDType table missing stock value %d", w)
		}
	}
}

// TestImplicitEnumValueLiteral pins the table decode: a
// reviewed entry renders as the same typed basic literal an
// explicit enum member would carry (LitInt / LitString), and
// the zero entry is detectable for fail-closed resolution.
func TestImplicitEnumValueLiteral(t *testing.T) {
	m := dialect.ImplicitEnumValues()
	iv := m["ItemIDType.DefaultFist"].LiteralValue()
	if iv.Kind != dialect.LitInt {
		t.Fatalf("ItemIDType.DefaultFist literal kind = %v, want LitInt", iv.Kind)
	}
	if n, ok := iv.Int64(); !ok || n != 1 {
		t.Errorf("ItemIDType.DefaultFist literal = %d/%v, want 1", n, ok)
	}
	sv := m["EffectType.Ammo"].LiteralValue()
	if sv.Kind != dialect.LitString || sv.StrVal() != "VFX_INGAME_WS_WATER_BULLET" {
		t.Errorf("EffectType.Ammo literal = kind %v %q, want LitString VFX_INGAME_WS_WATER_BULLET", sv.Kind, sv.StrVal())
	}
	if (dialect.ImplicitEnumValue{}).IsZero() != true {
		t.Errorf("zero entry must report IsZero")
	}
	if m["ItemIDType.DefaultFist"].IsZero() {
		t.Errorf("reviewed entry must not report IsZero")
	}
}
