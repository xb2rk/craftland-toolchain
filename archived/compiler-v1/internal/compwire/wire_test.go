package compwire_test

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"

	"craftland/compiler/internal/compwire"
)

// These tests exercise only the exported compwire API exactly as
// internal/wrapper and cmd/fakefc consume it (DecodeMsg/EncodeMsg over
// the shared Schemas table, ParseFields/EncodeFields on the raw layer,
// and the blob envelope). They are the direct codec tests for the
// package the wrapper's TestReplayCompilerSchema guard relies on.

func strField(m *compwire.Msg, f int) string {
	if m == nil || len(m.V[f]) == 0 {
		return ""
	}
	s, _ := m.V[f][0].(string)
	return s
}

func varField(m *compwire.Msg, f int) (uint64, bool) {
	if m == nil || len(m.V[f]) == 0 {
		return 0, false
	}
	u, ok := m.V[f][0].(uint64)
	return u, ok
}

func msgField(m *compwire.Msg, f int) *compwire.Msg {
	if m == nil || len(m.V[f]) == 0 {
		return nil
	}
	sub, _ := m.V[f][0].(*compwire.Msg)
	return sub
}

func msgListField(m *compwire.Msg, f int) []*compwire.Msg {
	if m == nil {
		return nil
	}
	var out []*compwire.Msg
	for _, v := range m.V[f] {
		if sub, ok := v.(*compwire.Msg); ok {
			out = append(out, sub)
		}
	}
	return out
}

// nestedGraph builds a Graph with every shape the codec must round-trip:
// nested messages (VarDef -> VarValue, Rule -> FuncCaller -> params and a
// sub-caller), a packed repeated field (FuncCaller.ParamTypes), and a
// list-valued VarValue.
func nestedGraph() *compwire.Msg {
	return &compwire.Msg{V: map[int][]any{
		1: {"./Assets/Scripts/A.fcg"},
		5: {"GraphA"},
		2: {&compwire.Msg{V: map[int][]any{
			1: {uint64(9)},
			2: {&compwire.Msg{V: map[int][]any{
				1: {"caller"},
				2: {"Invoke"},
				3: {uint64(1050)},
				7: {[]uint64{1, 2, 300}},
				9: {uint64(7)},
				4: {&compwire.Msg{V: map[int][]any{
					5: {uint64(42)},
					7: {"arg"},
					2: {&compwire.Msg{V: map[int][]any{5: {uint64(43)}}}},
				}}},
				5: {&compwire.Msg{V: map[int][]any{
					2: {"Nested"},
					3: {uint64(11)},
				}}},
			}}},
		}}},
		3: {&compwire.Msg{V: map[int][]any{
			1: {"fakevar_regID"},
			2: {"regID"},
			3: {uint64(5)},
			4: {&compwire.Msg{V: map[int][]any{
				5:  {uint64(42)},
				7:  {"reg-1"},
				16: {uint64(1)},
				17: {uint64(100873)},
			}}},
		}}},
		4: {&compwire.Msg{V: map[int][]any{
			1: {"fn"},
			2: {"DoThing"},
			3: {uint64(77)},
			7: {[]uint64{9, 8}},
			8: {&compwire.Msg{V: map[int][]any{
				1: {uint64(0)},
				2: {uint64(3)},
				3: {uint64(4)},
			}}},
		}}},
	}}
}

func TestCodecNestedRoundTrip(t *testing.T) {
	g := nestedGraph()
	encoded := compwire.EncodeMsg(g, "Graph")
	g2 := compwire.DecodeMsg(encoded, "Graph")

	if got := strField(g2, 1); got != "./Assets/Scripts/A.fcg" {
		t.Fatalf("Graph.ID = %q", got)
	}
	if got := strField(g2, 5); got != "GraphA" {
		t.Fatalf("Graph.Name = %q", got)
	}
	if len(g2.U) != 0 {
		t.Fatalf("schema-conformant graph gained unknown fields: %+v", g2.U)
	}

	rules := msgListField(g2, 2)
	if len(rules) != 1 {
		t.Fatalf("Rules = %d, want 1", len(rules))
	}
	if et, ok := varField(rules[0], 1); !ok || et != 9 {
		t.Fatalf("Rule.EventType = %d ok=%v, want 9", et, ok)
	}
	caller := msgField(rules[0], 2)
	if caller == nil {
		t.Fatal("Rule.CallerData missing after round-trip")
	}
	if got := strField(caller, 2); got != "Invoke" {
		t.Fatalf("CallerData.Name = %q, want Invoke", got)
	}
	if got := msgField(caller, 5); got == nil || strField(got, 2) != "Nested" {
		t.Fatalf("CallerData.SubCallerData = %+v, want Nested", got)
	}

	params := msgListField(caller, 4)
	if len(params) != 1 {
		t.Fatalf("CallerData.Params = %d, want 1", len(params))
	}
	if v, ok := varField(params[0], 5); !ok || v != 42 {
		t.Fatalf("Param.IntValue = %d ok=%v, want 42", v, ok)
	}
	if got := strField(params[0], 7); got != "arg" {
		t.Fatalf("Param.StringValue = %q, want arg", got)
	}
	listVal := msgListField(params[0], 2)
	if len(listVal) != 1 {
		t.Fatalf("Param.ListValue = %d, want 1", len(listVal))
	}
	if v, ok := varField(listVal[0], 5); !ok || v != 43 {
		t.Fatalf("ListValue.IntValue = %d ok=%v, want 43", v, ok)
	}

	vars := msgListField(g2, 3)
	if len(vars) != 1 {
		t.Fatalf("Variables = %d, want 1", len(vars))
	}
	if got := strField(vars[0], 2); got != "regID" {
		t.Fatalf("VarDef.Name = %q, want regID", got)
	}
	val := msgField(vars[0], 4)
	if val == nil {
		t.Fatal("VarDef.Value missing after round-trip")
	}
	if v, ok := varField(val, 17); !ok || v != 100873 {
		t.Fatalf("VarValue.Int64Value = %d ok=%v, want 100873", v, ok)
	}
	if v, ok := varField(val, 16); !ok || v != 1 {
		t.Fatalf("VarValue.IsInt64 = %d ok=%v, want 1", v, ok)
	}

	// Byte-stable: encode(decode(encode(m))) == encode(m).
	if re := compwire.EncodeMsg(g2, "Graph"); !bytes.Equal(re, encoded) {
		t.Fatalf("round-trip not byte-stable:\n first: %x\nsecond: %x", encoded, re)
	}
}

func TestCodecPackedRepeatedRoundTrip(t *testing.T) {
	// FuncCaller.ParamTypes (field 7) and UgcType.BaseTypeIDs (field 2)
	// are KPacked in Schemas.
	fc := &compwire.Msg{V: map[int][]any{
		2: {"DoThing"},
		7: {[]uint64{1, 2, 300, 0}},
	}}
	got := compwire.DecodeMsg(compwire.EncodeMsg(fc, "FuncCaller"), "FuncCaller")
	if len(got.V[7]) != 1 {
		t.Fatalf("ParamTypes occurrences = %d, want 1 packed value", len(got.V[7]))
	}
	packed, ok := got.V[7][0].([]uint64)
	if !ok {
		t.Fatalf("ParamTypes type = %T, want []uint64", got.V[7][0])
	}
	if !reflect.DeepEqual(packed, []uint64{1, 2, 300, 0}) {
		t.Fatalf("ParamTypes = %v, want [1 2 300 0]", packed)
	}

	ut := &compwire.Msg{V: map[int][]any{
		2: {[]uint64{10, 20}},
		3: {[]uint64{30}},
		4: {uint64(6)},
		5: {"MyType"},
	}}
	gotUT := compwire.DecodeMsg(compwire.EncodeMsg(ut, "UgcType"), "UgcType")
	if p, ok := gotUT.V[2][0].([]uint64); !ok || !reflect.DeepEqual(p, []uint64{10, 20}) {
		t.Fatalf("BaseTypeIDs = %v ok=%v, want [10 20]", gotUT.V[2], ok)
	}
	if p, ok := gotUT.V[3][0].([]uint64); !ok || !reflect.DeepEqual(p, []uint64{30}) {
		t.Fatalf("AcceptTypeIDs = %v ok=%v, want [30]", gotUT.V[3], ok)
	}
	if re := compwire.EncodeMsg(gotUT, "UgcType"); !bytes.Equal(re, compwire.EncodeMsg(ut, "UgcType")) {
		t.Fatal("UgcType packed round-trip not byte-stable")
	}
}

func TestCodecUnknownFieldsPreserved(t *testing.T) {
	g := &compwire.Msg{V: map[int][]any{1: {"./x.fcg"}, 5: {"X"}}}
	raw := append(compwire.EncodeMsg(g, "Graph"),
		compwire.EncodeFields([]compwire.RawField{
			{Num: 99, Wire: 0, Var: 7},
			{Num: 100, Wire: 2, Data: []byte("keep-me")},
			{Num: 101, Wire: 5, Data: []byte{1, 2, 3, 4}},
		})...)

	m := compwire.DecodeMsg(raw, "Graph")
	// hasUnknownFields-equivalent detection in compwire terms: Msg.U.
	if len(m.U) != 3 {
		t.Fatalf("unknown fields = %+v, want 3 preserved verbatim in Msg.U", m.U)
	}
	if m.U[0].Num != 99 || m.U[0].Wire != 0 || m.U[0].Var != 7 {
		t.Fatalf("unknown varint field changed: %+v", m.U[0])
	}
	if m.U[1].Num != 100 || string(m.U[1].Data) != "keep-me" {
		t.Fatalf("unknown length-delimited field changed: %+v", m.U[1])
	}
	if m.U[2].Num != 101 || !bytes.Equal(m.U[2].Data, []byte{1, 2, 3, 4}) {
		t.Fatalf("unknown fixed32 field changed: %+v", m.U[2])
	}
	if _, known := m.V[99]; known {
		t.Fatal("unknown field 99 must not land in schema values")
	}

	// Unknown fields survive decode -> encode -> decode.
	m2 := compwire.DecodeMsg(compwire.EncodeMsg(m, "Graph"), "Graph")
	if len(m2.U) != 3 {
		t.Fatalf("unknown fields lost on re-encode: %+v", m2.U)
	}
	for i := range m.U {
		a, b := m.U[i], m2.U[i]
		if a.Num != b.Num || a.Wire != b.Wire || a.Var != b.Var || !bytes.Equal(a.Data, b.Data) {
			t.Fatalf("unknown field %d changed across re-encode: %+v -> %+v", i, a, b)
		}
	}
	if got := strField(m2, 5); got != "X" {
		t.Fatalf("known field alongside unknowns changed: Name = %q", got)
	}
}

func TestRawFieldsRoundTripPreservesOrder(t *testing.T) {
	want := []compwire.RawField{
		{Num: 5, Wire: 0, Var: 300},
		{Num: 1, Wire: 2, Data: []byte("hello")},
		{Num: 9, Wire: 5, Data: []byte{1, 2, 3, 4}},
		{Num: 10, Wire: 1, Data: []byte{1, 2, 3, 4, 5, 6, 7, 8}},
		{Num: 5, Wire: 0, Var: 0},
	}
	got := compwire.ParseFields(compwire.EncodeFields(want))
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("raw round-trip changed fields:\n got: %+v\nwant: %+v", got, want)
	}
}

func TestBlobEnvelopeRoundTrip(t *testing.T) {
	inner := compwire.EncodeMsg(nestedGraph(), "Graph")
	got := compwire.DecodeMsg(compwire.UnwrapBlob(compwire.WrapBlob(inner)), "Graph")
	if strField(got, 5) != "GraphA" {
		t.Fatalf("blob round-trip Name = %q, want GraphA", strField(got, 5))
	}
	// UnwrapBlob of a payload with no field-2 envelope returns it unchanged.
	bare := compwire.EncodeFields([]compwire.RawField{{Num: 1, Wire: 2, Data: []byte("x")}})
	if !bytes.Equal(compwire.UnwrapBlob(bare), bare) {
		t.Fatal("UnwrapBlob changed a bare payload")
	}
}

func TestMalformedInputNoPanic(t *testing.T) {
	good := compwire.EncodeFields([]compwire.RawField{{Num: 1, Wire: 2, Data: []byte("ok")}})
	cases := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"truncated tag varint", []byte{0x80}},
		{"truncated value varint", []byte{0x08, 0x80}},
		{"truncated length varint", []byte{0x0a, 0x80}},
		{"length beyond input", []byte{0x0a, 0x05, 'a'}},
		{"huge length varint", []byte{0x0a, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}},
		{"bad wire type 3", []byte{0x0b}},
		{"bad wire type 4", []byte{0x0c}},
		{"bad wire type 6", []byte{0x0e}},
		{"bad wire type 7", []byte{0x0f}},
		{"truncated fixed32", []byte{0x0d, 0x01, 0x02}},
		{"truncated fixed64", []byte{0x09, 0x01, 0x02, 0x03}},
		{"good prefix then bad wire type", append(append([]byte{}, good...), 0x0b, 0x01)},
		{"good prefix then truncated length", append(append([]byte{}, good...), 0x0a, 0x05, 'a')},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Parse stops at the first malformed field; it must not panic.
			fields := compwire.ParseFields(tc.data)
			_ = compwire.EncodeFields(fields)
			for schema := range compwire.Schemas {
				m := compwire.DecodeMsg(tc.data, schema)
				if m == nil {
					t.Fatalf("DecodeMsg(%q) returned nil", schema)
				}
				_ = compwire.EncodeMsg(m, schema)
			}
			_ = compwire.UnwrapBlob(tc.data)
		})
	}
}

func TestMalformedKeepsValidPrefix(t *testing.T) {
	good := []compwire.RawField{
		{Num: 1, Wire: 2, Data: []byte("ok")},
		{Num: 5, Wire: 0, Var: 300},
	}
	data := append(compwire.EncodeFields(good), 0x0b) // bad wire type
	got := compwire.ParseFields(data)
	if !reflect.DeepEqual(got, good) {
		t.Fatalf("valid prefix not kept:\n got: %+v\nwant: %+v", got, good)
	}
	m := compwire.DecodeMsg(data, "Graph")
	if strField(m, 1) != "ok" {
		t.Fatalf("valid prefix string lost: %q", strField(m, 1))
	}
}

// FuzzWireRoundTrip pins the codec's core invariant on arbitrary bytes:
// parse -> encode -> parse yields the identical field list (parse stops
// at the first malformed field, so the property is over the accepted
// prefix). Seed corpus runs as unit tests under `go test`; fuzzing with
// -fuzz for a bounded duration is a manual audit step. (Moved from
// internal/compwire/wire_test.go (historical name: internal/wrapper/wire_test.go) in refactor P2; the round-trip and
// unknown-field cases above already cover the deterministic subset.)
func FuzzWireRoundTrip(f *testing.F) {
	f.Add([]byte{})
	f.Add(compwire.EncodeFields([]compwire.RawField{{Num: 1, Wire: 2, Data: []byte("hello")}, {Num: 5, Wire: 0, Var: 300}}))
	f.Add(compwire.EncodeFields([]compwire.RawField{{Num: 9, Wire: 5, Data: []byte{1, 2, 3, 4}}, {Num: 10, Wire: 1, Data: []byte{5, 6, 7, 8, 9, 10, 11, 12}}}))
	f.Add([]byte{0xff, 0xff, 0x01, 0x08, 0x96, 0x01})
	f.Fuzz(func(t *testing.T, data []byte) {
		fields1 := compwire.ParseFields(data)
		fields2 := compwire.ParseFields(compwire.EncodeFields(fields1))
		if len(fields1) != len(fields2) {
			t.Fatalf("field count changed: %d -> %d (input %x)", len(fields1), len(fields2), data)
		}
		for i := range fields1 {
			a, b := fields1[i], fields2[i]
			if a.Num != b.Num || a.Wire != b.Wire || a.Var != b.Var || !bytes.Equal(a.Data, b.Data) {
				t.Fatalf("field %d changed: %+v -> %+v (input %x)", i, a, b, data)
			}
		}
		for schema := range compwire.Schemas {
			m := compwire.DecodeMsg(data, schema)
			if m == nil {
				t.Fatalf("compwire.DecodeMsg(%q) returned nil", schema)
			}
			_ = compwire.EncodeMsg(m, schema)
		}
		if !reflect.DeepEqual(compwire.ParseFields(compwire.EncodeFields(fields1)), fields1) {
			t.Fatalf("round-trip not stable for %x", data)
		}
	})
}

func TestAppendVarintRoundTrip(t *testing.T) {
	values := []uint64{0, 1, 127, 128, 300, 1 << 32, 1<<63 - 1, 1 << 63, ^uint64(0)}
	for _, v := range values {
		enc := compwire.AppendVarint(nil, v)
		got, n := binary.Uvarint(enc)
		if got != v || n != len(enc) {
			t.Errorf("AppendVarint(%d) = % x, Uvarint decode = %d (%d bytes)", v, enc, got, n)
		}
	}
	// AppendVarint appends to dst without disturbing the prefix.
	enc := compwire.AppendVarint([]byte{0xff}, 300)
	if enc[0] != 0xff {
		t.Errorf("AppendVarint clobbered prefix byte: % x", enc)
	}
	if got, n := binary.Uvarint(enc[1:]); got != 300 || n != len(enc)-1 {
		t.Errorf("AppendVarint prefix decode = %d (%d bytes), want 300", got, n)
	}
}
