package assembly_test

import (
	"testing"

	"craftland/compiler-v2/assembly"
	"craftland/compiler-v2/parser"
	"craftland/compiler-v2/wire"
)

// Stock CustomEvent shape (V1 compwire Schemas): ID=1 varint, Name=2
// string, ArgsType=3 packed, ArgsName=5 string per parameter. The
// descriptor previously had no CustomEvent fields, so assembly emitted
// every field with number 0.
func TestAssemblyEventWireFields(t *testing.T) {
	lk, bi, _ := setup(t)
	src := []byte("event Ping(x int, y string)\n")
	f, diags := parser.Parse(src, 1)
	if len(diags) != 0 {
		t.Fatalf("parse: %+v", diags)
	}
	bf := bindForTest(t, bi, "Events.fcc", src, f)
	_, blob, asmDiags := assembly.EmitAssembly(f, bf, lk, "Events.fcc")
	if len(asmDiags) != 0 {
		t.Fatalf("assembly diags: %+v", asmDiags)
	}
	inner, err := wire.UnwrapBlob(blob, lk.ABI().GraphEnvelopeNo)
	if err != nil {
		t.Fatal(err)
	}
	eventData := findVectorPayload(t, inner, 3)
	if eventData == nil {
		t.Fatal("CustomEventData field 3 missing from assembly blob")
	}
	fields, err := wire.Decode(eventData)
	if err != nil {
		t.Fatal(err)
	}
	byNo := map[uint32][][]byte{}
	for _, fld := range fields {
		byNo[uint32(fld.No)] = append(byNo[uint32(fld.No)], fld.Bytes)
	}
	if _, ok := byNo[1]; !ok {
		t.Fatalf("CustomEvent.ID (1) missing; fields=%v", byNo)
	}
	if names := byNo[2]; len(names) != 1 || string(names[0]) != "Ping" {
		t.Fatalf("CustomEvent.Name (2) = %q, want Ping", names)
	}
	if _, ok := byNo[3]; !ok {
		t.Fatalf("CustomEvent.ArgsType (3) missing; fields=%v", byNo)
	}
	if argNames := byNo[5]; len(argNames) != 2 {
		t.Fatalf("CustomEvent.ArgsName (5) count = %d, want 2", len(argNames))
	}
}
