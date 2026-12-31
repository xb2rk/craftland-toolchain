package emit_test

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/builtin"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/lower"
	"craftland/compiler-v2/parser"
	"craftland/compiler-v2/sema"
	"craftland/compiler-v2/validate"
	"craftland/compiler-v2/wire"
)

// bindForTest binds one parsed fixture through the sema pipeline (seed 100017).
func bindForTest(tb testing.TB, bi *builtin.Index, name string, src []byte, f *ast.File) *sema.BoundFile {
	tb.Helper()
	inputs := []sema.Input{{Path: name, Bytes: src}}
	ix, err := sema.BuildRegistry(bi, nil, nil, nil, inputs, nil)
	if err != nil {
		tb.Fatal(err)
	}
	bound, diags := sema.BindProject(ix, nil, inputs, []*ast.File{f}, 100017, nil)
	if len(diags) != 0 {
		tb.Fatalf("bind: %+v", diags)
	}
	return bound[0]
}

func testSetup(t testing.TB) (*dialect.Lookup, *builtin.Index) {
	t.Helper()
	desc, err := dialect.Default()
	if err != nil {
		t.Fatal(err)
	}
	lk, err := desc.BuildLookup()
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	b, err := os.ReadFile(filepath.Join(home, ".vscode", "extensions", "craftlandstudio.ffugclanguage-1.12.0", "library", "release", "BuiltinSymbol.json"))
	if err != nil {
		t.Skip(err)
	}
	bi, err := builtin.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return lk, bi
}

func TestEndToEndEmitValidateAndDeterminism(t *testing.T) {
	lk, bi := testSetup(t)
	src := []byte(`graph G {
  Count int = 0
  func Run(flag bool) int {
    var x = Count + 1
    var f float = 1.5
    if flag {
      return x
    }
    return 0
  }
}
`)
	f, pdiags := parser.Parse(src, 1)
	if len(pdiags) != 0 {
		t.Fatalf("parse: %+v", pdiags)
	}
	bf := bindForTest(t, bi, "G.fcg", src, f)
	prog, ldiags := lower.Lower(f, bf, "G.fcg", src)
	if len(ldiags) != 0 {
		t.Fatalf("lower: %+v", ldiags)
	}
	blob, ediags := emit.Emit(prog, lk)
	if len(ediags) != 0 {
		t.Fatalf("emit: %+v", ediags)
	}
	if vdiags := validate.ValidateGraphBytes(blob, lk); len(vdiags) != 0 {
		t.Fatalf("validate: %+v", vdiags)
	}
	blob2, _ := emit.Emit(prog, lk)
	if !bytes.Equal(blob, blob2) {
		t.Fatal("emit not deterministic")
	}
	// Verify envelope field 2 and float32 field 6 on the wire (F-M4B-002/006).
	abi := lk.ABI()
	inner, err := wire.UnwrapBlob(blob, abi.GraphEnvelopeNo)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := wire.Decode(inner)
	if err != nil {
		t.Fatal(err)
	}
	var findFloat func([]wire.RawField) bool
	findFloat = func(fs []wire.RawField) bool {
		for _, f := range fs {
			if uint32(f.No) == abi.FloatFieldNo && f.Wire == wire.WireFixed32 && len(f.Bytes) == 4 {
				if math.Float32frombits(binary.LittleEndian.Uint32(f.Bytes)) == 1.5 {
					return true
				}
			}
			if f.Wire == wire.WireLen {
				if subs, err := wire.Decode(f.Bytes); err == nil && findFloat(subs) {
					return true
				}
			}
		}
		return false
	}
	if !findFloat(fields) {
		t.Fatal("float32 field 6 (1.5) not found on the wire")
	}
}

func TestValidateFailsClosedOnCorruptEnvelopeAndBadWire(t *testing.T) {
	lk, _ := testSetup(t)
	for _, data := range [][]byte{
		{},
		{0x08, 0x01},                  // wrong envelope field
		{0x12, 0x05, 0x0a, 0x02, 'a'}, // truncated inner
		{0x12, 0x02, 0x0b, 0x01},      // unsupported wire type 3
		{0x12, 0x02, 0x32, 0x01},      // f6 string instead of varint
	} {
		if d := validate.ValidateGraphBytes(data, lk); len(d) == 0 {
			t.Fatalf("corrupt blob accepted: %x", data)
		}
	}
}
