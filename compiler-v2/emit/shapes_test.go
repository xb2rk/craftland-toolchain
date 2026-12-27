package emit_test

import (
	"strings"
	"testing"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/lower"
	"craftland/compiler-v2/parser"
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
