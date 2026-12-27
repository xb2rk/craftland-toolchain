package assembly_test

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"craftland/compiler-v2/assembly"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/parser"
	"craftland/compiler-v2/wire"
)

// findVarValueField walks decoded LEN fields recursively looking for a
// VarValue vector field (8/10/11) payload.
func findVectorPayload(t *testing.T, data []byte, wantNo contract.FieldNo) []byte {
	t.Helper()
	fields, err := wire.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fields {
		if f.No == wantNo && f.Wire == wire.WireLen {
			return f.Bytes
		}
		if f.Wire == wire.WireLen {
			if got := findVectorPayloadOpt(f.Bytes, wantNo); got != nil {
				return got
			}
		}
	}
	return nil
}

func findVectorPayloadOpt(data []byte, wantNo contract.FieldNo) []byte {
	fields, err := wire.Decode(data)
	if err != nil {
		return nil
	}
	for _, f := range fields {
		if f.No == wantNo && f.Wire == wire.WireLen {
			return f.Bytes
		}
		if f.Wire == wire.WireLen {
			if got := findVectorPayloadOpt(f.Bytes, wantNo); got != nil {
				return got
			}
		}
	}
	return nil
}

// Stock shape for a Vector2 enum item (V1 compwire.VarValueVector2):
// VarValue field 11 carrying component-tagged fixed32 payload, zero
// components omitted.
func TestAssemblyVectorEnumWireShape(t *testing.T) {
	lk, bi, _ := setup(t)
	src := []byte("enum Offset { Ahead = Vector2{1.0, 2.0} }\n")
	f, diags := parser.Parse(src, 1)
	if len(diags) != 0 {
		t.Fatalf("parse: %+v", diags)
	}
	bf := bindForTest(t, bi, "Types.fcc", src, f)
	_, blob, asmDiags := assembly.EmitAssembly(f, bf, lk, "Types.fcc")
	for _, d := range asmDiags {
		if d.Rule == contract.RuleEnumElementTypeMismatch {
			t.Fatalf("vector enum rejected as mismatched: %+v", d)
		}
	}
	inner, err := wire.UnwrapBlob(blob, lk.ABI().GraphEnvelopeNo)
	if err != nil {
		t.Fatal(err)
	}
	got := findVectorPayload(t, inner, 11)
	var want bytes.Buffer
	for i, v := range []float32{1.0, 2.0} {
		want.WriteByte(byte((i+1)<<3 | 5))
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], math.Float32bits(v))
		want.Write(b[:])
	}
	if !bytes.Equal(got, want.Bytes()) {
		t.Fatalf("Vector2 payload = % x, want % x", got, want.Bytes())
	}
}

func TestAssemblyMixedEnumMismatchDiag(t *testing.T) {
	lk, bi, _ := setup(t)
	src := []byte("enum Score { A = 0  B = \"bee\" }\n")
	f, diags := parser.Parse(src, 1)
	if len(diags) != 0 {
		t.Fatalf("parse: %+v", diags)
	}
	bf := bindForTest(t, bi, "Types.fcc", src, f)
	_, _, asmDiags := assembly.EmitAssembly(f, bf, lk, "Types.fcc")
	found := false
	for _, d := range asmDiags {
		if d.Rule == contract.RuleEnumElementTypeMismatch {
			found = true
		}
	}
	if !found {
		t.Fatalf("mixed enum produced no EnumElementTypeMismatch diag: %+v", asmDiags)
	}
}
