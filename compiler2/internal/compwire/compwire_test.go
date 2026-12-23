package compwire

import (
	"bytes"
	"math"
	"testing"
)

func mustCodec(t *testing.T) *Codec {
	t.Helper()
	c, err := New(OB56WireSchemaID)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func sampleGraph() *Message {
	rules := NewMessage("Rule")
	rules.SetVar(RuleFieldEventType, 42)
	caller := funcCaller("Invoke GetLocalVarByIndex", 95)
	rules.SetMsg(RuleFieldCallerData, caller)

	params := NewMessage("VarValue")
	params.SetVar(VarValueFieldIntValue, 7)

	g := NewMessage("Graph")
	g.SetStr(GraphFieldID, "blob-id")
	g.AddMsg(GraphFieldRules, rules)
	g.SetStr(GraphFieldName, "Probe")
	g.SetVar(GraphFieldDeclare, 13)
	_ = params
	return g
}

func funcCaller(name string, typ uint64) *Message {
	fc := NewMessage("FuncCaller")
	fc.SetStr(FuncCallerFieldName, name)
	fc.SetVar(FuncCallerFieldType, typ)
	p := NewMessage("VarValue")
	p.SetVar(VarValueFieldIntValue, 3)
	fc.AddMsg(FuncCallerFieldParams, p)
	return fc
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	c := mustCodec(t)
	data, err := c.Encode(sampleGraph())
	if err != nil {
		t.Fatal(err)
	}
	got := c.Decode(data, "Graph")
	if got.Str(GraphFieldName) != "Probe" || got.Str(GraphFieldID) != "blob-id" {
		t.Fatalf("decoded header wrong: %+v", got)
	}
	rules := got.Msgs(GraphFieldRules)
	if len(rules) != 1 {
		t.Fatalf("rules = %d", len(rules))
	}
	if v, _ := rules[0].Var(RuleFieldEventType); v != 42 {
		t.Fatalf("event type = %d", v)
	}
	// Re-encode must be byte-stable (deterministic ordering).
	data2, err := c.Encode(got)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, data2) {
		t.Fatalf("re-encode differs:\n%x\n%x", data, data2)
	}
}

func TestEncodeAllKinds(t *testing.T) {
	c := mustCodec(t)
	callee := funcCaller("Invoke Foo", 1012)
	callee.SetPacked(FuncCallerFieldParamTypes, []uint64{3, 5, 108})

	bf := NewMessage("BigFloatValue")
	bf.SetVar(BigFloatFieldMantissa, 12345)
	bf.SetVar(BigFloatFieldExponent, 2)
	vv := NewMessage("VarValue")
	vv.SetVar(VarValueFieldIsInt64, 1)
	vv.SetVar(VarValueFieldInt64Value, 99)
	vv.SetMsg(VarValueFieldBigFloatValue, bf)
	fixed := math.Float32bits(1.5)
	vv.SetBytes(VarValueFieldFloatValue, KFixed, []byte{0, 0, byte(fixed >> 16), byte(fixed >> 8)})
	// Correct fixed bytes from the float bits.
	b := make([]byte, 4)
	b[3] = byte(fixed)
	b[2] = byte(fixed >> 8)
	b[1] = byte(fixed >> 16)
	b[0] = byte(fixed >> 24)
	vv.SetBytes(VarValueFieldFloatValue, KFixed, b)
	vv.SetBytes(VarValueFieldVector3Value, KOpaque, []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12})
	callee.AddMsg(FuncCallerFieldParams, vv)
	callee.SetMsg(FuncCallerFieldSubCallerData, funcCaller("Invoke Bar", 100))

	data, err := c.Encode(callee)
	if err != nil {
		t.Fatal(err)
	}
	got := c.Decode(data, "FuncCaller")
	if got.Str(FuncCallerFieldName) != "Invoke Foo" {
		t.Fatalf("name = %q", got.Str(FuncCallerFieldName))
	}
	if packed := got.Packed(FuncCallerFieldParamTypes); len(packed) != 3 || packed[2] != 108 {
		t.Fatalf("packed = %v", packed)
	}
	params := got.Msgs(FuncCallerFieldParams)
	if len(params) != 2 {
		t.Fatalf("params = %d", len(params))
	}
	if v, _ := params[1].Var(VarValueFieldInt64Value); v != 99 {
		t.Fatalf("int64 param = %d", v)
	}
	if fb := params[1].Msg(VarValueFieldBigFloatValue); fb == nil {
		t.Fatal("bigfloat sub-message lost")
	}
	if got.Msg(FuncCallerFieldSubCallerData) == nil {
		t.Fatal("sub-caller lost")
	}
}

func TestValidateRejectsUnknownFieldAndWrongKind(t *testing.T) {
	c := mustCodec(t)
	m := NewMessage("Graph")
	m.SetVar(99, 1)
	if _, err := c.Encode(m); err == nil {
		t.Fatal("unknown field must fail validation")
	}
	m2 := NewMessage("Graph")
	m2.SetVar(GraphFieldName, 1) // Name is KStr in schema
	if _, err := c.Encode(m2); err == nil {
		t.Fatal("wrong kind must fail validation")
	}
	m3 := NewMessage("NoSuchSchema")
	m3.SetVar(1, 1)
	if _, err := c.Encode(m3); err == nil {
		t.Fatal("unknown schema must fail validation")
	}
}

func TestUnknownFieldsPreserved(t *testing.T) {
	c := mustCodec(t)
	// Hand-build bytes: field 99 varint 7 + Graph.Name "X".
	var raw []byte
	raw = appendVarint(raw, uint64(99<<3|0))
	raw = appendVarint(raw, 7)
	raw = appendVarint(raw, uint64(GraphFieldName<<3|2))
	raw = appendVarint(raw, 1)
	raw = append(raw, 'X')
	got := c.Decode(raw, "Graph")
	if len(got.Unknown) != 1 || got.Unknown[0].Num != 99 {
		t.Fatalf("unknown not preserved: %+v", got.Unknown)
	}
	if got.Str(GraphFieldName) != "X" {
		t.Fatalf("name = %q", got.Str(GraphFieldName))
	}
	data, err := c.Encode(got)
	if err != nil {
		t.Fatal(err)
	}
	// Encoding emits fields in ascending number order, so field 5
	// now precedes field 99; the decoded content must be identical.
	again := c.Decode(data, "Graph")
	if again.Str(GraphFieldName) != "X" || len(again.Unknown) != 1 || again.Unknown[0].Var != 7 {
		t.Fatalf("unknown-preserved roundtrip = %+v", again)
	}
}

func TestWrapUnwrapBlob(t *testing.T) {
	c := mustCodec(t)
	inner, err := c.Encode(sampleGraph())
	if err != nil {
		t.Fatal(err)
	}
	blob := c.WrapBlob(inner)
	if got := c.UnwrapBlob(blob); !bytes.Equal(got, inner) {
		t.Fatal("unwrap mismatch")
	}
	// Unwrap is identity only when the payload has no field 2 of
	// its own (a Graph's Rules field *is* field 2, by design).
	vv := NewMessage("VarValue")
	vv.SetVar(VarValueFieldIntValue, 5)
	vvBytes, err := c.Encode(vv)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.UnwrapBlob(vvBytes); !bytes.Equal(got, vvBytes) {
		t.Fatal("unwrap of field-2-free input must be identity")
	}
}

func TestFieldNumbersMatchSchema(t *testing.T) {
	c := mustCodec(t)
	checks := []struct {
		schema string
		num    int
		name   string
	}{
		{"Graph", GraphFieldID, "ID"},
		{"FuncCaller", FuncCallerFieldType, "Type"},
		{"VarValue", VarValueFieldFloatValue, "FloatValue"},
		{"UgcType", UgcTypeFieldGenericsID, "GenericsID"},
		{"CustomEvent", CustomEventFieldArgsName, "ArgsName"},
		{"CustomEvent", CustomEventFieldAttribute, "Attribute"},
	}
	for _, chk := range checks {
		spec, ok := c.Table[chk.schema][chk.num]
		if !ok || spec.Name != chk.name {
			t.Errorf("%s.%d = %+v (ok=%v), want name %s", chk.schema, chk.num, spec, ok, chk.name)
		}
	}
}

func TestNewUnknownSchemaFails(t *testing.T) {
	if _, err := New("nope-9"); err == nil {
		t.Fatal("unknown wire schema must fail closed")
	}
}

func FuzzDecodeEncodeRoundTrip(f *testing.F) {
	f.Add([]byte{0x0a, 0x01, 'X', 0x78, 0x07})
	f.Add([]byte{0xff, 0xff, 0xff})
	c, err := New(OB56WireSchemaID)
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		g := c.Decode(data, "Graph")
		out, err := c.Encode(g)
		if err != nil {
			return // validation rejects some decodable shapes; fine
		}
		g2 := c.Decode(out, "Graph")
		out2, err := c.Encode(g2)
		if err != nil {
			t.Fatalf("re-encode failed: %v", err)
		}
		if !bytes.Equal(out, out2) {
			t.Fatalf("not a fixed point:\n%x\n%x", out, out2)
		}
	})
}

func BenchmarkEncodeDecodeGraph(b *testing.B) {
	c, err := New(OB56WireSchemaID)
	if err != nil {
		b.Fatal(err)
	}
	data, err := c.Encode(sampleGraph())
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got := c.Decode(data, "Graph")
		if _, err := c.Encode(got); err != nil {
			b.Fatal(err)
		}
	}
}
