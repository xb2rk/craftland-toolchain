package wire_test

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/wire"
)

var kindByName = map[string]wire.MessageKind{
	"Graph": wire.MsgGraph, "Rule": wire.MsgRule, "VarDef": wire.MsgVarDef,
	"FuncCaller": wire.MsgFuncCaller, "FuncDefParam": wire.MsgFuncDefParam,
	"VarValue": wire.MsgVarValue, "BigFloatValue": wire.MsgBigFloatValue,
	"MapValue": wire.MsgMapValue, "Assembly": wire.MsgAssembly,
	"TypeTree": wire.MsgTypeTree, "UgcType": wire.MsgUgcType,
	"TypeProp": wire.MsgTypeProp, "TypeComp": wire.MsgTypeComp,
	"EnumType": wire.MsgEnumType, "EnumItem": wire.MsgEnumItem,
	"CustomEvent": wire.MsgCustomEvent, "CustomAPI": wire.MsgCustomAPI,
	"CustomParam": wire.MsgCustomParam,
}

type roundTripCase struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	InputHex    string `json:"inputHex"`
	ExpectedHex string `json:"expectedHex"`
}

type roundTripFixture struct {
	Provenance string          `json:"provenance"`
	Cases      []roundTripCase `json:"cases"`
}

func loadRoundTrips(t *testing.T) roundTripFixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "core", "wire-schema", "roundtrip.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f roundTripFixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) == 0 {
		t.Fatal("fixture has no cases")
	}
	return f
}

// TestRoundTripFixture pins decode->encode byte stability against
// the golden fixture: shapes per schema kind, unknown fields and
// wire-type mismatches preserved verbatim, canonical ordering.
func TestRoundTripFixture(t *testing.T) {
	for _, tc := range loadRoundTrips(t).Cases {
		t.Run(tc.Name, func(t *testing.T) {
			kind, ok := kindByName[tc.Kind]
			if !ok {
				t.Fatalf("fixture kind %q not in test map", tc.Kind)
			}
			in, err := hex.DecodeString(tc.InputHex)
			if err != nil {
				t.Fatal(err)
			}
			got := wire.EncodeMsg(wire.DecodeMsg(in, kind))
			want, err := hex.DecodeString(tc.ExpectedHex)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("encode(decode(%x)) = %x, want %x", in, got, want)
			}
		})
	}
}

func TestRawFieldsPreserveOrder(t *testing.T) {
	in, _ := hex.DecodeString("9806072a0147")
	fields := wire.ParseFields(in)
	if len(fields) != 2 || fields[0].Num != 99 || fields[1].Num != 5 {
		t.Fatalf("ParseFields = %+v", fields)
	}
	if got := wire.EncodeFields(fields); !reflect.DeepEqual(got, in) {
		t.Fatalf("EncodeFields(ParseFields) = %x, want %x", got, in)
	}
	// Malformed tail stops parsing without panicking and keeps
	// the valid prefix (V3 fuzz-found guards).
	if got := wire.ParseFields([]byte{0x0a, 0x05, 'x'}); len(got) != 0 {
		t.Fatalf("truncated length payload: got %d fields, want 0", len(got))
	}
	// Valid field followed by a truncated length-delimited tail:
	// the prefix survives intact.
	prefix := []byte{0x08, 0x96, 0x01, 0x0a, 0x05, 'x'}
	if got := wire.ParseFields(prefix); len(got) != 1 || got[0].Num != 1 || got[0].Var != 150 {
		t.Fatalf("malformed tail: got %+v, want [field 1 varint 150]", got)
	}
	// Unknown wire type (6) terminates parsing at the prefix.
	badWire := []byte{0x08, 0x01, 0x0e, 0x00}
	if got := wire.ParseFields(badWire); len(got) != 1 || got[0].Var != 1 {
		t.Fatalf("bad wire type: got %+v, want [field 1 varint 1]", got)
	}
	// Truncated fixed32 tail likewise keeps the prefix only.
	truncFixed := []byte{0x08, 0x01, 0x0d, 0x00, 0x00}
	if got := wire.ParseFields(truncFixed); len(got) != 1 {
		t.Fatalf("truncated fixed: got %+v, want 1 field", got)
	}
}

func TestVarValueConstructors(t *testing.T) {
	if v, ok := wire.VarValueInt(-5).GetVar(wire.VarValue_IntValue); !ok || v != ^uint64(4) {
		t.Fatalf("VarValueInt(-5) = %d,%v (two's complement uint64 expected)", v, ok)
	}
	if v, ok := wire.VarValueBool(true).GetVar(wire.VarValue_BoolValue); !ok || v != 1 {
		t.Fatalf("VarValueBool(true) = %d,%v", v, ok)
	}
	if v, ok := wire.VarValueBool(false).GetVar(wire.VarValue_BoolValue); !ok || v != 0 {
		t.Fatalf("VarValueBool(false) = %d,%v", v, ok)
	}
	if got := wire.VarValueFloat(1.5).GetBytes(wire.VarValue_FloatValue); !reflect.DeepEqual(got, []byte{0x00, 0x00, 0xc0, 0x3f}) {
		t.Fatalf("VarValueFloat bytes = %x", got)
	}
	if got := wire.VarValueString("hi").GetString(wire.VarValue_StringValue); got != "hi" {
		t.Fatalf("VarValueString = %q", got)
	}
	m := wire.VarValueInt64(42)
	if v, _ := m.GetVar(wire.VarValue_IsInt64); v != 1 {
		t.Fatalf("VarValueInt64 IsInt64 = %d", v)
	}
	if v, _ := m.GetVar(wire.VarValue_Int64Value); v != 42 {
		t.Fatalf("VarValueInt64 value = %d", v)
	}
	z := wire.BoxedInt64Value(0)
	if _, ok := z.GetVar(wire.VarValue_Int64Value); ok {
		t.Fatal("BoxedInt64Value(0) must omit the value field")
	}
	// Vectors omit zero components; field tags are (index+1)<<3|5.
	wantVec := []byte{0x0d, 0x00, 0x00, 0x80, 0x3f, 0x1d, 0x00, 0x00, 0x00, 0x40}
	if got := wire.VarValueVector3(1, 0, 2).GetBytes(wire.VarValue_Vector3Value); !reflect.DeepEqual(got, wantVec) {
		t.Fatalf("VarValueVector3(1,0,2) = %x, want %x", got, wantVec)
	}
	if got := wire.VarValueVector2(0, 0).GetBytes(wire.VarValue_Vector2Value); len(got) != 0 {
		t.Fatalf("VarValueVector2(0,0) payload = %x, want empty", got)
	}
	// Phase 8R Increment 4: the encoder consumes frontend-
	// parsed decimal parts; spelling rejection moved to the
	// frontend parse (pinned in frontend/ast literal tests).
	bigFloatOf := func(text string) *wire.Msg {
		neg := strings.HasPrefix(text, "-")
		s := strings.TrimPrefix(text, "-")
		kind := dialect.LitInt
		if strings.ContainsAny(s, ".eE") {
			kind = dialect.LitFloat
		}
		lv := ast.ParseLiteralValue(kind, s, neg)
		dec, ok := lv.DecimalOf()
		if !ok {
			t.Fatalf("test spelling %q has no decimal parts", text)
		}
		return wire.VarValueBigFloat(dec)
	}
	bf := bigFloatOf("1.50e3")
	sub := bf.GetMessage(wire.VarValue_BigFloatValue)
	if sub == nil {
		t.Fatal("VarValueBigFloat missing sub-message")
	}
	if v, _ := sub.GetVar(wire.BigFloatValue_Mantissa); v != 15 {
		t.Fatalf("mantissa = %d, want 15", v)
	}
	if v, _ := sub.GetVar(wire.BigFloatValue_Exponent); v != 2 {
		t.Fatalf("exponent = %d, want 2", v)
	}
	bfNeg := bigFloatOf("-0.5e-2")
	subNeg := bfNeg.GetMessage(wire.VarValue_BigFloatValue)
	if v, _ := subNeg.GetVar(wire.BigFloatValue_Mantissa); v != ^uint64(4) {
		t.Fatalf("neg mantissa = %d, want -5 as uint64", v)
	}
	if v, _ := subNeg.GetVar(wire.BigFloatValue_Exponent); v != ^uint64(2) {
		t.Fatalf("neg exponent = %d, want -3 as uint64", v)
	}
	bfZero := bigFloatOf("0")
	if bfZero.GetMessage(wire.VarValue_BigFloatValue) == nil {
		t.Fatal("VarValueBigFloat(0) must produce an empty BigFloatValue sub-message")
	}
	// Stock rounding probes P6/P7 (Increment 0): every literal
	// rounds to 18 significant decimal digits.
	bfCases := []struct {
		text string
		mant uint64
		exp  int64
	}{
		{"123456789012345678901234567890", 123456789012345679, 12},
		{"-123456789012345678901234567890", ^uint64(123456789012345678), 12}, // -123456789012345679 as uint64 wrap
		{"99999999999999999999", 1, 20},
		{"1.25e100", 125, 98},
		{"12345678901234567890", 123456789012345679, 2},
		{"1234567890123456789", 123456789012345679, 1},
		{"0.1", 1, -1},
		{"3.141592653589793238462643", 314159265358979324, -17},
		{"987654321.123456789", 987654321123456789, -9},
	}
	for _, tc := range bfCases {
		v := bigFloatOf(tc.text)
		sub := v.GetMessage(wire.VarValue_BigFloatValue)
		mant, _ := sub.GetVar(wire.BigFloatValue_Mantissa)
		exp, _ := sub.GetVar(wire.BigFloatValue_Exponent)
		if mant != tc.mant || int64(exp) != tc.exp {
			t.Errorf("VarValueBigFloat(%q) = %d e%d, want %d e%d", tc.text, mant, int64(exp), tc.mant, tc.exp)
		}
	}
}

func TestTypedAccessorsAndSetters(t *testing.T) {
	m := wire.NewMsg(wire.MsgGraph)
	m.Set(wire.Graph_Name, wire.StringValue("G"))
	m.Add(wire.Graph_Rules, wire.MessageValue{Msg: wire.NewMsg(wire.MsgRule)})
	m.Add(wire.Graph_Rules, wire.MessageValue{Msg: wire.NewMsg(wire.MsgRule)})
	if got := m.GetString(wire.Graph_Name); got != "G" {
		t.Fatalf("GetString = %q", got)
	}
	if got := m.GetMessages(wire.Graph_Rules); len(got) != 2 {
		t.Fatalf("GetMessages = %d, want 2", len(got))
	}
	// Set replaces, Add appends.
	m.Set(wire.Graph_Name, wire.StringValue("H"))
	if got := m.GetString(wire.Graph_Name); got != "H" {
		t.Fatalf("after Set = %q", got)
	}
	// Wrong-kind value for the field is a programmer error.
	assertPanics(t, "Set incompatible value kind", func() {
		m.Set(wire.Graph_Name, wire.VarintValue(1))
	})
	// Wrong-message field handle is a programmer error.
	assertPanics(t, "GetString with foreign field", func() {
		_ = m.GetString(wire.VarValue_StringValue)
	})
	// Nil message accessors stay safe (V3 semantics).
	var nilMsg *wire.Msg
	if nilMsg.GetString(wire.Graph_Name) != "" || nilMsg.Encode() != nil {
		t.Fatal("nil Msg accessors must return zero values")
	}
}

// Audit additions (Step 1): Values/GetPacked/Quaternion/schema
// accessors had no direct tests.
func TestMsgValuesCopyAndPackedGetter(t *testing.T) {
	m := wire.NewMsg(wire.MsgGraph)
	m.Add(wire.Graph_Rules, wire.MessageValue{Msg: wire.NewMsg(wire.MsgRule)})
	m.Add(wire.Graph_Rules, wire.MessageValue{Msg: wire.NewMsg(wire.MsgRule)})

	vs := m.Values(wire.Graph_Rules)
	if len(vs) != 2 {
		t.Fatalf("Values = %d, want 2", len(vs))
	}
	vs[0] = wire.StringValue("mutated")
	if again := m.Values(wire.Graph_Rules); len(again) != 2 {
		t.Fatalf("Values after caller mutation = %d, want internal copy intact (2)", len(again))
	}
	if got := m.Values(wire.Graph_Name); got != nil {
		t.Fatalf("Values of unset field = %v, want nil", got)
	}
	var nilMsg *wire.Msg
	if nilMsg.Values(wire.Graph_Rules) != nil {
		t.Errorf("nil Msg Values must be nil")
	}
	// No packed field is stored under a string field: getter nils.
	m.Set(wire.Graph_Name, wire.StringValue("G"))
	if got := m.GetPacked(wire.Graph_Name); got != nil {
		t.Fatalf("GetPacked on string field = %v, want nil", got)
	}
	if nilMsg.GetPacked(wire.Graph_Name) != nil {
		t.Errorf("nil Msg GetPacked must be nil")
	}
	// Wrong-kind first values read as zero, never panic.
	if v, ok := m.GetVar(wire.Graph_Name); ok || v != 0 {
		t.Errorf("GetVar on string field = %d/%v, want 0/false", v, ok)
	}
}

func TestVarValueQuaternionAndSchemaAccessors(t *testing.T) {
	// Components are float32 LE at tags (index+1)<<3|5; zeros omitted.
	want := []byte{0x25, 0x00, 0x00, 0x80, 0x3f} // component 3 = 1.0
	if got := wire.VarValueQuaternion([]float64{0, 0, 0, 1}).GetBytes(wire.VarValue_QuaternionValue); !reflect.DeepEqual(got, want) {
		t.Fatalf("Quaternion payload = %x, want %x", got, want)
	}
	if got := wire.VarValueQuaternion([]float64{0, 0, 0, 0}).GetBytes(wire.VarValue_QuaternionValue); len(got) != 0 {
		t.Fatalf("all-zero Quaternion payload = %x, want empty", got)
	}
	if f := wire.Graph_Name; f.Message() != wire.MsgGraph || f.Num() <= 0 {
		t.Errorf("Graph_Name Message/Num = %v/%d", f.Message(), f.Num())
	}
	if got := wire.MsgGraph.String(); got != "Graph" {
		t.Errorf("MsgGraph.String() = %q, want Graph", got)
	}
	if got := wire.MessageKind(250).String(); got != "Unknown" {
		t.Errorf("unknown MessageKind String() = %q, want Unknown", got)
	}
}

func assertPanics(t *testing.T, name string, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatalf("%s: expected panic", name)
		}
	}()
	fn()
}

func TestBlobWrapUnwrap(t *testing.T) {
	inner := []byte{0x28, 0xac, 0x02}
	wrapped := wire.WrapBlob(inner)
	if got := wire.UnwrapBlob(wrapped); !reflect.DeepEqual(got, inner) {
		t.Fatalf("UnwrapBlob(WrapBlob) = %x, want %x", got, inner)
	}
	plain := []byte{0x08, 0x01}
	if got := wire.UnwrapBlob(plain); !reflect.DeepEqual(got, plain) {
		t.Fatalf("UnwrapBlob(non-blob) = %x, want input unchanged", got)
	}
}

func TestDecodeUnknownKindPreservesEverything(t *testing.T) {
	in, _ := hex.DecodeString("2a0147")
	m := wire.DecodeMsg(in, wire.MsgUnknown)
	if len(m.U) != 1 || m.U[0].Num != 5 {
		t.Fatalf("unknown-kind decode U = %+v", m.U)
	}
	if got := wire.EncodeMsg(m); !reflect.DeepEqual(got, in) {
		t.Fatalf("re-encode = %x, want %x", got, in)
	}
	if got := wire.DecodeMsg(nil, wire.MsgGraph); got == nil || len(got.V) != 0 {
		t.Fatal("empty decode must produce an empty Msg")
	}
}

func BenchmarkEncodeDecodeVarValue(b *testing.B) {
	m := wire.VarValueInt64(123456)
	for i := 0; i < b.N; i++ {
		data := wire.EncodeMsg(m)
		_ = wire.DecodeMsg(data, wire.MsgVarValue)
	}
}
