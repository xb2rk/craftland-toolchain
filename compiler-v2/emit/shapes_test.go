package emit_test

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/lower"
	"craftland/compiler-v2/parser"
	"craftland/compiler-v2/sema"
	"craftland/compiler-v2/wire"
)

func emitOne(t *testing.T, src string) []byte {
	t.Helper()
	lk, bi := testSetup(t)
	b := []byte(src)
	f, diags := parser.Parse(b, 1)
	if len(diags) != 0 {
		t.Fatalf("parse: %+v", diags)
	}
	bf := bindForTest(t, bi, "G.fcg", b, f)
	prog, diags := lower.Lower(f, bf, "G.fcg", b)
	if len(diags) != 0 {
		t.Fatalf("lower: %+v", diags)
	}
	blobs, diags := emit.EmitAll(prog, lk)
	if len(diags) != 0 {
		t.Fatalf("emit: %+v", diags)
	}
	if len(blobs) != 1 {
		t.Fatalf("blobs = %d, want 1", len(blobs))
	}
	return blobs[0]
}

// findMessages walks every LEN payload recursively and returns the
// raw bytes of messages whose field 2 is the given string (FuncCaller
// Name), or whose field 2 is absent when name is empty is not used.
func findCallers(t *testing.T, data []byte, name string) [][]byte {
	t.Helper()
	var out [][]byte
	var walk func([]byte)
	walk = func(d []byte) {
		fields, err := wire.Decode(d)
		if err != nil {
			return
		}
		if s, ok := fieldString(fields, 2); ok && s == name {
			out = append(out, d)
		}
		for _, f := range fields {
			if f.Wire == wire.WireLen {
				walk(f.Bytes)
			}
		}
	}
	walk(data)
	return out
}

func fieldString(fields []wire.RawField, no contract.FieldNo) (string, bool) {
	for _, f := range fields {
		if f.No == no && f.Wire == wire.WireLen {
			return string(f.Bytes), true
		}
	}
	return "", false
}

func decodeFields(t *testing.T, data []byte) []wire.RawField {
	t.Helper()
	fields, err := wire.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	return fields
}

func fieldsByNo(fields []wire.RawField, no contract.FieldNo) []wire.RawField {
	var out []wire.RawField
	for _, f := range fields {
		if f.No == no {
			out = append(out, f)
		}
	}
	return out
}

// V1 lowerLocal always pairs DefLocalVar with boxedTypeOrInt64
// (BoxedInt64Value): f17 present whenever the storage ID is nonzero,
// including scalar-literal inits.
func TestEmitDefLocalVarTypeInfoCarriesTypeID(t *testing.T) {
	blob := emitOne(t, "graph G {\n  func Run() int {\n    var x int = 0\n    return x\n  }\n}\n")
	callers := findCallers(t, blob, "Invoke DefLocalVar")
	if len(callers) != 1 {
		t.Fatalf("DefLocalVar callers = %d, want 1", len(callers))
	}
	params := fieldsByNo(decodeFields(t, callers[0]), 4)
	if len(params) != 3 {
		t.Fatalf("DefLocalVar params = %d, want 3", len(params))
	}
	typeInfo := decodeFields(t, params[2].Bytes)
	if len(fieldsByNo(typeInfo, 17)) != 1 {
		t.Fatalf("type-info VarValue missing field 17 (Int64Value): %v", typeInfo)
	}
	if len(fieldsByNo(typeInfo, 16)) != 1 {
		t.Fatalf("type-info VarValue missing field 16 (IsInt64)")
	}
}

// V1 lowerParams: out params get IsUpvalue=1 and Type=PinString, and
// the owning FuncCaller gets UseUpvalue=1.
func TestEmitOutParamDefParamShape(t *testing.T) {
	blob := emitOne(t, "graph G {\n  func P(out var a int, b string) {\n    a = 3\n  }\n}\n")
	// The function's own caller is the block caller named P (field 2).
	callers := findCallers(t, blob, "P")
	if len(callers) == 0 {
		t.Fatalf("no caller named P in blob")
	}
	// Use the caller that carries DefParamInfos (field 8).
	var main []byte
	for _, c := range callers {
		if len(fieldsByNo(decodeFields(t, c), 8)) > 0 {
			main = c
			break
		}
	}
	if main == nil {
		t.Fatal("no DefParamInfos on P caller")
	}
	top := decodeFields(t, main)
	if len(fieldsByNo(top, 6)) != 1 {
		t.Fatalf("UseUpvalue (field 6) missing on out-param function caller")
	}
	defs := fieldsByNo(top, 8)
	if len(defs) != 2 {
		t.Fatalf("DefParamInfos = %d, want 2", len(defs))
	}
	out0 := decodeFields(t, defs[0].Bytes)
	if len(fieldsByNo(out0, 1)) != 1 {
		t.Fatalf("out param missing IsUpvalue (field 1): %v", out0)
	}
	typ := fieldsByNo(out0, 2)
	if len(typ) != 1 || typ[0].Var != 5 {
		t.Fatalf("out param Type = %v, want PinString 5", typ)
	}
	if len(fieldsByNo(out0, 3)) != 1 {
		t.Fatalf("out param missing OutType (field 3)")
	}
	plain := decodeFields(t, defs[1].Bytes)
	if len(fieldsByNo(plain, 1)) != 0 {
		t.Fatalf("non-out param unexpectedly has IsUpvalue")
	}
}

// A graph field initialized with an enum ident-literal
// (IdentLiteralValueExpr, e.g. `X int = Stage.Ready`) must lower to
// the member's scalar value in VarDef.Value, not to an empty VarValue
// that the codec then skips.
func TestEmitEnumIdentLiteralFieldInit(t *testing.T) {
	lk, bi := testSetup(t)
	header := []byte("enum Stage { Empty = 0  Ready = 2 }\n")
	src := []byte("import \"./Types.fcc\" as Types\n\ngraph G {\n  X int = Stage.Ready\n}\n")
	hf, diags := parser.Parse(header, 1)
	if len(diags) != 0 {
		t.Fatalf("parse header: %+v", diags)
	}
	gf, diags := parser.Parse(src, 1)
	if len(diags) != 0 {
		t.Fatalf("parse graph: %+v", diags)
	}
	inputs := []sema.Input{{Path: "Types.fcc", Bytes: header}, {Path: "G.fcg", Bytes: src}}
	ix, err := sema.BuildRegistry(bi, nil, nil, nil, inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	bound, diags := sema.BindProject(ix, nil, inputs, []*ast.File{hf, gf}, 100017, nil)
	if len(diags) != 0 {
		t.Fatalf("bind: %+v", diags)
	}
	prog, diags := lower.Lower(gf, bound[1], "G.fcg", src)
	if len(diags) != 0 {
		t.Fatalf("lower: %+v", diags)
	}
	blobs, diags := emit.EmitAll(prog, lk)
	if len(diags) != 0 {
		t.Fatalf("emit: %+v", diags)
	}
	var found []wire.RawField
	var walk func([]byte)
	walk = func(d []byte) {
		fields, err := wire.Decode(d)
		if err != nil {
			return
		}
		if s, ok := fieldString(fields, 2); ok && s == "X" {
			if vals := fieldsByNo(fields, 4); len(vals) == 1 {
				found = decodeFields(t, vals[0].Bytes)
			}
		}
		for _, f := range fields {
			if f.Wire == wire.WireLen {
				walk(f.Bytes)
			}
		}
	}
	walk(blobs[0])
	if found == nil {
		t.Fatal("VarDef for X has no Value field")
	}
	ints := fieldsByNo(found, 5)
	if len(ints) != 1 || ints[0].Var != 2 {
		t.Fatalf("VarDef.Value IntValue = %v, want 2 (Stage.Ready)", found)
	}
}

// Collection reads use the mirror List/Map API callers
// (ListGetElement / MapGetValue), not the transitional builtin "Get".
func TestEmitCollectionReadShape(t *testing.T) {
	blob := emitOne(t, "graph G {\n  func Run(xs List<int>) int {\n    var s int = xs[0]\n    return s\n  }\n}\n")
	if !strings.Contains(string(blob), "ListGetElement") {
		t.Fatal("wire missing ListGetElement caller name")
	}
	if strings.Contains(string(blob), "Get\"") && strings.Contains(string(blob), "Invoke Get\n") {
		t.Fatal("wire still uses transitional Invoke Get")
	}
	mapBlob := emitOne(t, "graph G {\n  func Run(m Map<string, int>) int {\n    var s int = m[\"k\"]\n    return s\n  }\n}\n")
	if !strings.Contains(string(mapBlob), "MapGetValue") {
		t.Fatal("wire missing MapGetValue caller name")
	}
}

func collectMessages(data []byte, fn func(fields []wire.RawField)) {
	fields, err := wire.Decode(data)
	if err != nil {
		return
	}
	fn(fields)
	for _, f := range fields {
		if f.Wire == wire.WireLen {
			collectMessages(f.Bytes, fn)
		}
	}
}

func vectorPayloadBytes(vals ...float32) []byte {
	var out []byte
	for i, v := range vals {
		if v == 0 {
			continue
		}
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], math.Float32bits(v))
		out = append(out, byte((i+1)<<3|5))
		out = append(out, b[:]...)
	}
	return out
}

// A literal Vector3 initializer encodes as VarValue field 8 with
// component-tagged fixed32 payload (V1 VarValueVector3), not as a
// ListValue of FloatValues.
func TestEmitVectorLiteralShape(t *testing.T) {
	blob := emitOne(t, "graph G {\n  func Run() int {\n    var a Vector3 = Vector3{1.0, 2.0, 3.0}\n    return 0\n  }\n}\n")
	want := vectorPayloadBytes(1, 2, 3)
	found := false
	collectMessages(blob, func(fields []wire.RawField) {
		for _, f := range fields {
			if f.No == 8 && f.Wire == wire.WireLen && bytes.Equal(f.Bytes, want) {
				found = true
			}
		}
	})
	if !found {
		t.Fatal("no VarValue field 8 with Vector3(1,2,3) payload in blob")
	}
}

// Zero shapes: a defaulted Vector3 graph field carries an empty
// field-8 payload; a defaulted int64 field carries IsInt64 only.
func TestEmitZeroVectorAndInt64Fields(t *testing.T) {
	blob := emitOne(t, "graph G {\n  V Vector3\n  N int64\n}\n")
	var vectorZero, int64Zero bool
	collectMessages(blob, func(fields []wire.RawField) {
		name, ok := fieldString(fields, 2)
		if !ok {
			return
		}
		vals := fieldsByNo(fields, 4)
		if len(vals) != 1 {
			return
		}
		inner := decodeFields(t, vals[0].Bytes)
		switch name {
		case "V":
			if fs := fieldsByNo(inner, 8); len(fs) == 1 && len(fs[0].Bytes) == 0 {
				vectorZero = true
			}
		case "N":
			if len(fieldsByNo(inner, 16)) == 1 && len(fieldsByNo(inner, 17)) == 0 {
				int64Zero = true
			}
		}
	})
	if !vectorZero {
		t.Fatal("Vector3 zero field missing empty field-8 payload")
	}
	if !int64Zero {
		t.Fatal("int64 zero field missing IsInt64-only VarValue")
	}
}

// V1 loop operands are Vars ++ Values: range loops carry the key and
// value variable declaration spans as leading string params, index
// loops carry the induction variable span plus bounds (with a
// synthesized step for the two-bound form).
func TestEmitForLoopVarSpanParams(t *testing.T) {
	rangeBlob := emitOne(t, "graph G {\n  func Run(m Map<string, int>) int {\n    var s int = 0\n    for k, v in m { s = v }\n    return s\n  }\n}\n")
	callers := findCallers(t, rangeBlob, "Invoke ProcessCtlForLoopRange")
	if len(callers) != 1 {
		t.Fatalf("range callers = %d, want 1", len(callers))
	}
	params := fieldsByNo(decodeFields(t, callers[0]), 4)
	if len(params) != 3 {
		t.Fatalf("range params = %d, want key span + value span + iterable", len(params))
	}
	for i := 0; i < 2; i++ {
		inner := decodeFields(t, params[i].Bytes)
		strs := fieldsByNo(inner, 7)
		if len(strs) != 1 || !strings.Contains(string(strs[0].Bytes), "Assets/G.fcg:") {
			t.Fatalf("range param %d is not a span string VarValue: %v", i, inner)
		}
	}

	indexBlob := emitOne(t, "graph G {\n  func Run() int {\n    var s int = 0\n    for j = 1, 5 {\n      s = j\n    }\n    return s\n  }\n}\n")
	callers = findCallers(t, indexBlob, "Invoke ProcessCtlForIndex")
	if len(callers) != 1 {
		t.Fatalf("index callers = %d, want 1", len(callers))
	}
	params = fieldsByNo(decodeFields(t, callers[0]), 4)
	// induction span + start + end + synthesized step (1 < 5 => +1)
	if len(params) != 4 {
		t.Fatalf("index params = %d, want var span + 2 bounds + synthesized step", len(params))
	}
	inner := decodeFields(t, params[0].Bytes)
	if len(fieldsByNo(inner, 7)) != 1 {
		t.Fatalf("index param 0 is not the induction var span string")
	}
	step := decodeFields(t, params[3].Bytes)
	ints := fieldsByNo(step, 5)
	if len(ints) != 1 || ints[0].Var != 1 {
		t.Fatalf("synthesized step = %v, want IntValue 1", step)
	}
}

// V1 binary operand Pos is the leftmost operand span: the outer
// BitwiseCommon caller ID is the left operand's span, not the
// operator token's.
func TestEmitBinaryCallerUsesLeftSpan(t *testing.T) {
	blob := emitOne(t, "graph G {\n  func Run(a int, b int) int {\n    return a & b\n  }\n}\n")
	callers := findCallers(t, blob, "Invoke BitwiseCommon")
	if len(callers) != 1 {
		t.Fatalf("BitwiseCommon callers = %d, want 1", len(callers))
	}
	id, ok := fieldString(decodeFields(t, callers[0]), 1)
	if !ok {
		t.Fatal("BitwiseCommon caller has no ID")
	}
	// Line 3 is "    return a & b": 'a' is at column 11 (0-based),
	// '&' at 13.
	if !strings.HasSuffix(id, ":3:11") {
		t.Fatalf("BitwiseCommon caller ID = %q, want suffix :3:11 (left operand)", id)
	}
}
