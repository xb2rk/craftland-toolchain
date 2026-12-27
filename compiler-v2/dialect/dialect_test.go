package dialect

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"craftland/compiler-v2/contract"
)

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const testCompilerHash = "3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c"

func validDescriptor() Descriptor {
	return Descriptor{
		ID:               "ob56-1.14.0",
		CompilerVersion:  "1.14.0",
		GrammarVersion:   "fc-ob56-124rules-huong2",
		Pins:             ToolchainPins{Compiler: testCompilerHash, Libraries: testCompilerHash, Mirror: testCompilerHash, MetaTypeMap: testCompilerHash},
		Roles:            []RoleSpec{{Name: "DispatchEvent", Space: RoleEvent, Position: 0}},
		Opcodes:          []OpcodeEntry{{Name: "Add", Code: 1, Carrier: 1}},
		Carriers:         []CarrierSpec{{ID: 1, Name: "int", ZeroLiteral: "0", Kind: CarrierScalar}},
		WireSchemas:      []WireSchemaDef{{Kind: SchemaGraph, ID: 7, Name: "Graph", FieldCount: 20}},
		Features:         FeatureSet{TupleAssembly: true, EnforcePlatform: true},
		ImplicitEnumsSha: "fa4a25dfeae4ddc48174dca4d04c9d4dde896f4fdd395f74e20cf216b6ee4ba8",
	}
}

func TestDescriptorValidateFailClosed(t *testing.T) {
	d := validDescriptor()
	if err := d.Validate(); err != nil {
		t.Fatalf("valid descriptor rejected: %v", err)
	}
	mutations := []func(*Descriptor){
		func(d *Descriptor) { d.Pins.Compiler = "short" },
		func(d *Descriptor) { d.Opcodes = nil },
		func(d *Descriptor) { d.Carriers = nil },
		func(d *Descriptor) { d.WireSchemas = nil },
		func(d *Descriptor) { d.Opcodes = append(d.Opcodes, OpcodeEntry{Name: "Dup", Code: 1, Carrier: 1}) },
		func(d *Descriptor) { d.Roles = append(d.Roles, RoleSpec{Name: "Bad", Space: RoleSpace(99)}) },
	}
	for i, mutate := range mutations {
		m := validDescriptor()
		mutate(&m)
		if err := m.Validate(); err == nil {
			t.Fatalf("mutation %d accepted invalid descriptor", i)
		}
	}
}

func TestLoadDescriptorChecksImplicitEnumHash(t *testing.T) {
	implicit := []byte(`{"provenance":"reviewed stock 1.14.0"}`)
	sum := sha256.Sum256(implicit)
	d := validDescriptor()
	d.ImplicitEnumsSha = hex.EncodeToString(sum[:])
	raw := mustJSON(t, d)
	got, err := LoadDescriptor(raw, implicit)
	if err != nil {
		t.Fatalf("LoadDescriptor failed: %v", err)
	}
	if got.ID != d.ID || len(got.Opcodes) != 1 {
		t.Fatalf("unexpected descriptor: %+v", got)
	}
	if _, err := LoadDescriptor(raw, []byte("drift")); err == nil {
		t.Fatal("LoadDescriptor accepted implicit enum drift")
	}
	_ = contract.PhaseBind
}

func TestDefaultDescriptorLoadsWithPinnedData(t *testing.T) {
	d, err := Default()
	if err != nil {
		t.Fatalf("Default descriptor failed: %v", err)
	}
	if d.ID != "ob56-1.14.0" || len(d.Roles) == 0 {
		t.Fatalf("unexpected default descriptor: %+v", d)
	}
}
