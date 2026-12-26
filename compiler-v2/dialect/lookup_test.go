package dialect

import (
	"testing"

	"craftland/compiler-v2/contract"
)

func TestDescriptorRejectsMissingImplicitHashAndDuplicates(t *testing.T) {
	// A descriptor with no implicit-enum hash must fail closed so implicit
	// enum data can never be silently skipped.
	d := validDescriptor()
	if err := d.Validate(); err == nil {
		t.Fatal("ImplicitEnumsSha is empty but Validate succeeded")
	}
	d.ImplicitEnumsSha = "fa4a25dfeae4ddc48174dca4d04c9d4dde896f4fdd395f74e20cf216b6ee4ba8"
	if err := d.Validate(); err != nil {
		t.Fatalf("valid descriptor rejected: %v", err)
	}
	mutations := []struct {
		name   string
		mutate func(*Descriptor)
	}{
		{"short implicit hash", func(d *Descriptor) { d.ImplicitEnumsSha = "abc" }},
		{"duplicate carrier id", func(d *Descriptor) { d.Carriers = append(d.Carriers, d.Carriers[0]) }},
		{"duplicate carrier name", func(d *Descriptor) {
			d.Carriers = append(d.Carriers, CarrierSpec{ID: 9, Name: "int", ZeroLiteral: "0", Kind: CarrierScalar})
		}},
		{"duplicate wire schema kind", func(d *Descriptor) {
			d.WireSchemas = append(d.WireSchemas, d.WireSchemas[0])
		}},
		{"invalid schema kind", func(d *Descriptor) { d.WireSchemas[0].Kind = 99 }},
		{"opcode carrier missing", func(d *Descriptor) { d.Opcodes[0].Carrier = 0 }},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			m := validDescriptor()
			m.ImplicitEnumsSha = d.ImplicitEnumsSha
			tc.mutate(&m)
			if err := m.Validate(); err == nil {
				t.Fatalf("Validate accepted %s", tc.name)
			}
		})
	}
}

func TestLoadDescriptorRejectsTrailingAndUnknownFields(t *testing.T) {
	d := validDescriptor()
	d.ImplicitEnumsSha = "fa4a25dfeae4ddc48174dca4d04c9d4dde896f4fdd395f74e20cf216b6ee4ba8"
	raw := mustJSON(t, d)
	if _, err := LoadDescriptor(append(raw, []byte(` {"extra":1}`)...), nil); err == nil {
		t.Fatal("trailing JSON accepted")
	}
	withUnknown := append([]byte(`{"UnknownField":1,`), raw[1:]...)
	if _, err := LoadDescriptor(withUnknown, nil); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestLookupIndexedAccessAndFailClosed(t *testing.T) {
	desc, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	lookup, err := desc.BuildLookup()
	if err != nil {
		t.Fatal(err)
	}
	// Core: every pinned table is reachable by its typed key.
	if _, ok := lookup.OpcodeByCode(1); !ok {
		t.Fatal("opcode 1 missing")
	}
	if _, ok := lookup.OpcodeByName("ScalarInt"); !ok {
		t.Fatal("opcode name missing")
	}
	if _, ok := lookup.CarrierByID(3); !ok {
		t.Fatal("carrier 3 missing")
	}
	if _, ok := lookup.SchemaByKind(SchemaGraph); !ok {
		t.Fatal("graph schema missing")
	}
	if _, ok := lookup.RoleByName("DispatchEvent"); !ok {
		t.Fatal("role missing")
	}
	// False-positive guard: unknown keys never return a zero-value entry as valid.
	if _, ok := lookup.OpcodeByCode(contract.Opcode(999)); ok {
		t.Fatal("unknown opcode accepted")
	}
	if _, ok := lookup.CarrierByID(999); ok {
		t.Fatal("unknown carrier accepted")
	}
	if _, ok := lookup.SchemaByKind(SchemaManifest); ok {
		t.Fatal("unpinned manifest schema accepted")
	}
	if _, ok := lookup.RoleByName("NoSuchAPI"); ok {
		t.Fatal("unknown role accepted")
	}
}

func TestLoadDescriptorDefaultPassesImplicitHash(t *testing.T) {
	// Default() must verify embedded implicit_enums.json against the pin.
	if _, err := Default(); err != nil {
		t.Fatal(err)
	}
}
