package dialect

import "testing"

// The embedded implicit-enum table must decode the full reviewed 1325-member
// set (V1 profiles.json), hash-pinned in the descriptor.
func TestDefaultDescriptorImplicitEnumsDecoded(t *testing.T) {
	d, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, members := range d.ImplicitEnums {
		total += len(members)
	}
	if total != 1325 {
		t.Fatalf("implicit members decoded = %d, want 1325", total)
	}
	zombie, ok := d.ImplicitEnums["AIType"]["DrillZombie"]
	if !ok || zombie.Integer != 12 || zombie.LocalType != 282 {
		t.Fatalf("AIType.DrillZombie = %+v ok=%v", zombie, ok)
	}
	ammo, ok := d.ImplicitEnums["EffectType"]["Ammo"]
	if !ok || !ammo.IsString || ammo.Str != "VFX_INGAME_WS_WATER_BULLET" {
		t.Fatalf("EffectType.Ammo = %+v ok=%v", ammo, ok)
	}
}
