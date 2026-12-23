package dialect

import "testing"

func TestEmbeddedOB56DescriptorComplete(t *testing.T) {
	reg, err := DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	all := reg.All()
	if len(all) != 1 || all[0].ID != "ob56-1.14.0" {
		t.Fatalf("embedded registry = %+v", all)
	}
	d := all[0]
	if d.WireSchema != "ob56-wire-1" {
		t.Fatalf("WireSchema = %q", d.WireSchema)
	}
	if d.Opcodes["InvokeGraphFunc"] != 1012 || d.Opcodes["GlobalEntity"] != 10002 {
		t.Fatalf("opcode table wrong: %v", d.Opcodes)
	}
	if d.CarrierPins["int"] != 3 || d.CarrierPins["Type"] != 1027 {
		t.Fatalf("carrier pins wrong: %v", d.CarrierPins)
	}
	if d.GenericsTags["List"] != 1 || d.GenericsTags["Map"] != 216 {
		t.Fatalf("generics tags wrong: %v", d.GenericsTags)
	}
	if d.Profile.Toolchain.Compiler == "" || d.Profile.Floor == 0 {
		t.Fatalf("profile incomplete: %+v", d.Profile)
	}
	if len(d.ImplicitEnumValues) == 0 {
		t.Fatal("implicit enum values must be present as data")
	}
}

func TestValidateRejectsIncompleteDescriptor(t *testing.T) {
	reg, err := DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	base := reg.All()[0]

	bad := base
	bad.Opcodes = cloneMap(base.Opcodes)
	delete(bad.Opcodes, "Compare")
	if err := Validate(bad); err == nil {
		t.Fatal("missing opcode must fail validation")
	}
	bad = base
	bad.CarrierPins = cloneMap(base.CarrierPins)
	delete(bad.CarrierPins, "string")
	if err := Validate(bad); err == nil {
		t.Fatal("missing carrier pin must fail validation")
	}
	bad = base
	bad.GenericsTags = cloneMap(base.GenericsTags)
	delete(bad.GenericsTags, "Map")
	if err := Validate(bad); err == nil {
		t.Fatal("missing generics tag must fail validation")
	}
	bad = base
	bad.Profile.Toolchain.Compiler = "xyz"
	if err := Validate(bad); err == nil {
		t.Fatal("malformed toolchain hash must fail validation")
	}
}

func cloneMap(m map[string]uint64) map[string]uint64 {
	out := make(map[string]uint64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
