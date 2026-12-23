package carrier

import (
	"testing"

	"craftland/compiler/internal/dialect"
)

// TestForDescriptorPinsComeFromDescriptor pins the R1 contract:
// pin IDs are descriptor data. A descriptor whose pin disagrees with
// the mirror must fail validation, and a descriptor missing a
// required pin must be rejected at construction.
func TestForDescriptorPinsComeFromDescriptor(t *testing.T) {
	reg, err := dialect.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	d := reg.All()[0]
	cr, err := ForDescriptor(&d)
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]uint64{}
	for name, id := range d.CarrierPins {
		types[name] = id
	}
	if err := cr.ValidatePins(types); err != nil {
		t.Fatalf("descriptor pins must validate against matching mirror: %v", err)
	}
	types["int"] = 999
	if err := cr.ValidatePins(types); err == nil {
		t.Fatal("drifted int pin must fail ValidatePins")
	}

	bad := reg.All()[0]
	delete(bad.CarrierPins, "bool")
	if _, err := ForDescriptor(&bad); err == nil {
		t.Fatal("descriptor missing required pin must be rejected")
	}
	if id, ok := cr.PinID("Component"); !ok || id != 164 {
		t.Fatalf("PinID(Component) = %d,%v want 164,true", id, ok)
	}
}
