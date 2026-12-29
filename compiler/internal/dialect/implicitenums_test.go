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
