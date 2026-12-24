package toolchain

import (
	"testing"

	"craftland/compiler2/internal/dialect"
)

func TestValidatePinsRejectsPinMissingFromMirror(t *testing.T) {
	reg, err := dialect.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	d := reg.All()[0]
	mirror := &MirrorIndex{Types: map[string]uint64{}}
	for name, id := range d.CarrierPins {
		mirror.Types[name] = id
	}
	if err := validatePins(d, mirror); err != nil {
		t.Fatalf("complete mirror must validate: %v", err)
	}
	delete(mirror.Types, "FuncPoint")
	if err := validatePins(d, mirror); err == nil {
		t.Fatal("descriptor pin missing from mirror must fail validation")
	}
	mirror.Types["FuncPoint"] = 999999
	if err := validatePins(d, mirror); err == nil {
		t.Fatal("pin ID drift from mirror must fail validation")
	}
	// A descriptor pin outside the required list must still be
	// present in the mirror: every pin the descriptor claims is
	// reviewed data, silently absent pins hide mirror drift.
	mirror.Types["FuncPoint"] = d.CarrierPins["FuncPoint"]
	d2 := d
	d2.CarrierPins = make(map[string]uint64, len(d.CarrierPins)+1)
	for name, id := range d.CarrierPins {
		d2.CarrierPins[name] = id
	}
	d2.CarrierPins["FuturePin"] = 424242
	if err := validatePins(d2, mirror); err == nil {
		t.Fatal("optional descriptor pin missing from mirror must fail validation")
	}
}
