package emit

import (
	"testing"

	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/ir"
)

func testEmitter(t *testing.T) *emitter {
	t.Helper()
	desc, err := dialect.Default()
	if err != nil {
		t.Fatal(err)
	}
	lk, err := desc.BuildLookup()
	if err != nil {
		t.Fatal(err)
	}
	return &emitter{lookup: lk, diags: &diag.Collector{}}
}

// A descriptor-style opcode name that is not in the pinned descriptor is
// drift: binaryWire must fail closed with a diagnostic instead of
// silently falling back to the legacy arithmetic table.
func TestBinaryWireUnknownDescriptorOpcodeFailsClosed(t *testing.T) {
	e := testEmitter(t)
	e.binaryWire(&ir.BinaryValue{Op: ir.BinAdd, Opcode: "OpBogusMissing"})
	if len(e.diags.Sorted()) == 0 {
		t.Fatal("unknown descriptor opcode produced no diagnostic (silent fallback)")
	}
}

// Indirect intrinsic names (Connect, Math.fcc APIs) have no descriptor
// opcode by design and keep the legacy-table path without diagnostics.
func TestBinaryWireIndirectOpcodeStaysQuiet(t *testing.T) {
	e := testEmitter(t)
	name, _ := e.binaryWire(&ir.BinaryValue{Op: ir.BinAdd, Opcode: "Connect"})
	if len(e.diags.Sorted()) != 0 {
		t.Fatalf("indirect Connect produced diagnostics: %+v", e.diags.Sorted())
	}
	if name != "OpArithmetic" {
		t.Fatalf("Connect fallback = %q, want OpArithmetic", name)
	}
}

// Manually built IR (Opcode unset) keeps the legacy tables silently;
// this is the test-fixture path, not reachable from session.Compile.
func TestBinaryWireEmptyOpcodeStaysQuiet(t *testing.T) {
	e := testEmitter(t)
	name, sel := e.binaryWire(&ir.BinaryValue{Op: ir.BinAdd})
	if len(e.diags.Sorted()) != 0 {
		t.Fatalf("empty opcode produced diagnostics: %+v", e.diags.Sorted())
	}
	if name != "OpArithmetic" || sel != 1 {
		t.Fatalf("empty opcode = (%q, %d), want (OpArithmetic, 1)", name, sel)
	}
}
