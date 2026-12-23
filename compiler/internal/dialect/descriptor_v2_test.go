package dialect

import (
	"testing"
)

// TestOB56DescriptorCarriesOpcodeAndPinTables pins the R1 contract:
// the embedded OB56 descriptor is the single source of truth for
// opcode values and carrier mirror pins. If these values drift, the
// wire ABI drifted — this test must fail loudly.
func TestOB56DescriptorCarriesOpcodeAndPinTables(t *testing.T) {
	r, err := DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	all := r.All()
	if len(all) != 1 {
		t.Fatalf("embedded registry has %d descriptors, want 1 (OB56)", len(all))
	}
	d := all[0]
	if d.WireSchema != "ob56-wire-1" {
		t.Fatalf("WireSchema = %q, want ob56-wire-1", d.WireSchema)
	}
	wantOpcodes := map[string]uint64{
		"SetLocalVarByIndex": 94, "GetLocalVarByIndex": 95, "BitwiseCommon": 117,
		"ProcessCtlIf": 1001, "ProcessCtlReturn": 1006, "CodeBlock": 1011,
		"InvokeLocalFunc": 1014, "Compare": 1060, "Arithmetic": 1061, "Not": 1065,
		"DefLocalVar": 2004, "SetSelfGraphProperty": 2013, "GetSelfGraphProperty": 2014,
		"InvokeFunctionValue": 55, "StartFunctionValue": 56,
		"ProcessCtlForIndex": 1002, "ProcessCtlBreak": 1004, "ProcessCtlContinue": 1005,
		"ProcessCtlWhile": 1007, "InvokeGraphFunc": 1012, "StartGraphFunc": 1013,
		"InvokeLocalFuncAsync": 1015, "ProcessCtlForRange": 1020,
		"SetGraphField": 2002, "GetGraphField": 2003, "ThisEntity": 10000, "GlobalEntity": 10002,
	}
	for name, want := range wantOpcodes {
		if got := d.Opcodes[name]; got != want {
			t.Errorf("Opcodes[%q] = %d, want %d", name, got, want)
		}
	}
	wantPins := map[string]uint64{
		"object": 0, "bool": 2, "int": 3, "float": 4, "string": 5, "Vector3": 6,
		"Color": 87, "Vector2": 159, "int64": 108, "Type": 1027,
		"Component": 164, "EventID": 358, "Property": 180,
	}
	for name, want := range wantPins {
		if got, ok := d.CarrierPins[name]; !ok || got != want {
			t.Errorf("CarrierPins[%q] = %d (present %v), want %d", name, got, ok, want)
		}
	}
}

func TestDescriptorValidateRejectsMissingOpcode(t *testing.T) {
	r, err := DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	d := r.All()[0]
	delete(d.Opcodes, "InvokeGraphFunc")
	if err := Validate(d); err == nil {
		t.Fatal("descriptor missing required opcode must fail validation")
	}
	d2 := r.All()[0]
	delete(d2.CarrierPins, "int")
	if err := Validate(d2); err == nil {
		t.Fatal("descriptor missing required carrier pin must fail validation")
	}
}
