package emit_test

import (
	"strings"
	"testing"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/lower"
	"craftland/compiler-v2/parser"
	"craftland/compiler-v2/validate"
	"craftland/compiler-v2/wire"
)

const sampleGraph = `graph G {
  Count int = 0
  Price float = 1.5
  Name string = "alpha"
  func Run(flag bool) int {
    var x = Count + 1
    var s string = VFXType.Sphere
    if flag {
      return x
    }
    return 0
  }
}
`

func pipeline(tb testing.TB) []byte {
	tb.Helper()
	lk, bi := testSetup(tb)
	src := []byte(sampleGraph)
	f, diags := parser.Parse(src, 1)
	if len(diags) != 0 {
		tb.Fatalf("parse: %+v", diags)
	}
	bf := bindForTest(tb, bi, "G.fcg", src, f)
	prog, diags := lower.Lower(f, bf, "G.fcg", src)
	if len(diags) != 0 {
		tb.Fatalf("lower: %+v", diags)
	}
	blob, diags := emit.Emit(prog, lk)
	if len(diags) != 0 {
		tb.Fatalf("emit: %+v", diags)
	}
	if vdiags := validate.ValidateGraphBytes(blob, lk); len(vdiags) != 0 {
		tb.Fatalf("validate: %+v", vdiags)
	}
	return blob
}

func BenchmarkFullPipeline(b *testing.B) {
	lk, bi := testSetup(b)
	src := []byte(sampleGraph)
	f, diags := parser.Parse(src, 1)
	if len(diags) != 0 {
		b.Fatal(diags)
	}
	bf := bindForTest(b, bi, "G.fcg", src, f)
	prog, diags := lower.Lower(f, bf, "G.fcg", src)
	if len(diags) != 0 {
		b.Fatal(diags)
	}
	b.ReportAllocs()
	b.ResetTimer() // toolchain/mirror load excluded: measured once per session
	for range b.N {
		blob, diags := emit.Emit(prog, lk)
		if len(diags) != 0 {
			b.Fatal(diags)
		}
		if vdiags := validate.ValidateGraphBytes(blob, lk); len(vdiags) != 0 {
			b.Fatal(vdiags)
		}
	}
}

func BenchmarkEmitGraph(b *testing.B) {
	lk, bi := testSetup(b)
	src := []byte(sampleGraph)
	f, _ := parser.Parse(src, 1)
	bf := bindForTest(b, bi, "G.fcg", src, f)
	prog, _ := lower.Lower(f, bf, "G.fcg", src)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, diags := emit.Emit(prog, lk); len(diags) != 0 {
			b.Fatal(diags)
		}
	}
}

func BenchmarkValidateGraph(b *testing.B) {
	lk, _ := testSetup(b)
	blob := pipeline(b)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if diags := validate.ValidateGraphBytes(blob, lk); len(diags) != 0 {
			b.Fatal(diags)
		}
	}
}

func FuzzWireDecode(f *testing.F) {
	for _, seed := range [][]byte{
		{}, {0x08, 0x01}, {0x12, 0x02, 0x0a, 0x01},
		{0x12, 0x02, 0x0b, 0x01}, {0x32, 0x01, 0xff},
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		fields, err := wire.Decode(data)
		if err == nil {
			for _, fd := range fields {
				if fd.No == 0 || fd.Wire > 5 {
					t.Fatalf("accepted invalid field %+v", fd)
				}
			}
		}
	})
}

func FuzzValidateGraphBytes(f *testing.F) {
	valid := pipeline(f)
	f.Add(valid)
	f.Add([]byte{})
	f.Add([]byte{0x12, 0x02, 0x0b, 0x01})
	lk, _ := testSetup(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		_ = validate.ValidateGraphBytes(data, lk)
	})
}

func TestCoreEdgeAndFalsePositivePipeline(t *testing.T) {
	lk, bi := testSetup(t)
	// Edge: deep nesting (50 levels) must not panic or emit false diagnostics.
	var b strings.Builder
	b.WriteString("graph Deep {\n  Count int = 0\n  func Run() {\n")
	for range 50 {
		b.WriteString("    if true {\n")
	}
	b.WriteString("      Count = 1\n")
	for range 50 {
		b.WriteString("    }\n")
	}
	b.WriteString("  }\n}\n")
	src := []byte(b.String())
	f, diags := parser.Parse(src, 1)
	if len(diags) != 0 {
		t.Fatalf("deep nesting parse rejected: %+v", diags)
	}
	bf := bindForTest(t, bi, "Deep.fcg", src, f)
	prog, diags := lower.Lower(f, bf, "Deep.fcg", src)
	if len(diags) != 0 {
		t.Fatalf("deep nesting lower rejected: %+v", diags)
	}
	blob, diags := emit.Emit(prog, lk)
	if len(diags) != 0 || len(validate.ValidateGraphBytes(blob, lk)) != 0 {
		t.Fatalf("deep nesting emit/validate rejected: %+v", diags)
	}
	// Edge: literal extremes + empty string + negative float.
	ext := []byte(`graph E {
  A int64 = 9223372036854775807
  B float = -0.25
  C string = ""
  func F() {
    var x int = 0
    x++
  }
}
`)
	f2, diags := parser.Parse(ext, 1)
	if len(diags) != 0 {
		t.Fatalf("extreme parse: %+v", diags)
	}
	bf2 := bindForTest(t, bi, "E.fcg", ext, f2)
	prog2, _ := lower.Lower(f2, bf2, "E.fcg", ext)
	blob2, diags := emit.Emit(prog2, lk)
	if len(diags) != 0 || len(validate.ValidateGraphBytes(blob2, lk)) != 0 {
		t.Fatalf("extreme emit/validate: %+v", diags)
	}
	// False-positive guard: valid blob must never be rejected by validate.
	if v := validate.ValidateGraphBytes(pipeline(t), lk); len(v) != 0 {
		t.Fatalf("valid blob rejected (false positive): %+v", v)
	}
	// Wire roundtrip over typed values.
	vv, _ := lk.SchemaByName("VarValue")
	msg := contract.WireMessage{
		Schema: vv.ID,
		Fields: []contract.Field{
			{No: 4, Value: contract.BoolVal(true)},
			{No: 5, Value: contract.IntVal(-42)},
			{No: 6, Value: contract.FloatVal(3.5)},
			{No: 7, Value: contract.StrVal("hello")},
		},
	}
	enc, err := wire.Encode(msg, lk)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := wire.Decode(enc)
	if err != nil || len(dec) != 4 {
		t.Fatalf("wire roundtrip: %v %+v", err, dec)
	}
}
