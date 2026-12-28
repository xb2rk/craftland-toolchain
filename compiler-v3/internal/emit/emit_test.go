package emit_test

import (
	"testing"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/emit"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/lower"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/toolchain"
	"craftland/compiler-v3/internal/wire"
)

const testMirror = `{
  "FileSpaces": [
    {"Path": "StdLibrary.fcc", "Symbol": {
      "Components": [
        {"ID": 0, "Name": "object", "Props": null},
        {"ID": 2, "Name": "bool", "Props": null},
        {"ID": 3, "Name": "int", "Props": null},
        {"ID": 4, "Name": "float", "Props": null},
        {"ID": 5, "Name": "string", "Props": null},
        {"ID": 69, "Name": "BigFloat", "Props": null},
        {"ID": 87, "Name": "Color", "Props": null},
        {"ID": 108, "Name": "int64", "Props": null},
        {"ID": 358, "Name": "EventID", "Props": null}
      ],
      "APIs": [{"Name": "NativePrint", "ID": 700}]
    }}
  ]
}`

const emitLib = "func TakesInt(x int) int\n"

func emitProject(t *testing.T, src string) emit.Result {
	t.Helper()
	m, err := toolchain.ParseMirror([]byte(testMirror))
	if err != nil {
		t.Fatal(err)
	}
	libFiles := []source.File{
		{ID: 1, Path: "libs/Game.fcc", Digest: contract.SumSHA256([]byte(emitLib)), Bytes: []byte(emitLib)},
		{ID: 2, Path: "libs/StdLibrary.fcc", Digest: contract.SumSHA256([]byte("func NativePrint(s string)\n")), Bytes: []byte("func NativePrint(s string)\n")},
	}
	gen := toolchain.NewGenerationFromInputs("test", dialect.OB56Descriptor(), m, libFiles)
	files := []source.File{{ID: 1, Path: "main.fcg", Digest: contract.SumSHA256([]byte(src)), Bytes: []byte(src)}}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema diags: %+v", res.Diagnostics)
	}
	lowered, ldiags := lower.LowerProject(res)
	if len(ldiags) != 0 {
		t.Fatalf("lower diags: %+v", ldiags)
	}
	out := emit.EmitProject(lowered, res.Index, gen, sema.Allocate(res.Index, gen))
	if len(out.Diagnostics) != 0 {
		t.Fatalf("emit diags: %+v", out.Diagnostics)
	}
	return out
}

func msgVar(m *wire.Msg, field int) uint64 {
	v, _ := wire.MsgVar(m, field)
	return v
}

func TestEmitGraphStructure(t *testing.T) {
	src := "graph Main {\n  n int = 41\n  func G(x int) int {\n    return x + 1\n  }\n  func F(x int) int {\n    return G(x + n)\n  }\n}\n"
	out := emitProject(t, src)
	if len(out.Graphs) != 1 {
		t.Fatalf("graphs=%d", len(out.Graphs))
	}
	g := out.Graphs[0].Msg
	if wire.MsgStr(g, wire.GraphFieldName) != "Main" {
		t.Fatalf("graph name=%q", wire.MsgStr(g, wire.GraphFieldName))
	}
	vars := wire.MsgList(g, wire.GraphFieldVariables)
	if len(vars) != 1 || wire.MsgStr(vars[0], wire.VarDefFieldName) != "n" {
		t.Fatalf("vars=%v", vars)
	}
	if tid, ok := wire.MsgVar(vars[0], wire.VarDefFieldTypeID); !ok || tid != 3 {
		t.Fatalf("var type ID=%d,%v want mirror int 3", tid, ok)
	}
	initVal := wire.MsgFirst(vars[0], wire.VarDefFieldValue)
	if v, ok := wire.MsgVar(initVal, wire.VarValueFieldIntValue); !ok || v != 41 {
		t.Fatalf("init=%v,%v want 41", v, ok)
	}
	fns := wire.MsgList(g, wire.GraphFieldFunctions)
	if len(fns) != 2 {
		t.Fatalf("funcs=%d want G and F", len(fns))
	}
	var fMsg *wire.Msg
	for _, m := range fns {
		if wire.MsgStr(m, wire.FuncCallerFieldName) == "F" {
			fMsg = m
		}
	}
	if fMsg == nil {
		t.Fatalf("func F missing in %v", fns)
	}
	if rt, ok := wire.MsgVar(fMsg, wire.FuncCallerFieldReturnType); !ok || rt != 3 {
		t.Fatalf("return type=%d,%v want int 3", rt, ok)
	}
	if subs := wire.MsgList(fMsg, wire.FuncCallerFieldSubCallerData); len(subs) != 1 {
		t.Fatalf("body subs=%d want 1 (return)", len(subs))
	}
	// Round-trip through the wire codec must be stable.
	blob := wire.EncodeMsg(g, "Graph")
	back := wire.DecodeMsg(blob, "Graph")
	if wire.MsgStr(back, wire.GraphFieldName) != "Main" {
		t.Fatal("round-trip lost graph name")
	}
	_ = ir.ExprLiteral
}

func TestEmitLiteralCarriers(t *testing.T) {
	src := "graph Main {\n  a int64 = 1_000\n  b int = 0xFF\n  c float = 1.5e2\n  d string = \"hi\\n\"\n  e bool = true\n  f BigFloat = 2.5\n  g int = 7\n  h bool = false\n}\n"
	out := emitProject(t, src)
	vars := wire.MsgList(out.Graphs[0].Msg, wire.GraphFieldVariables)
	if len(vars) != 8 {
		t.Fatalf("vars=%d", len(vars))
	}
	byName := map[string]*wire.Msg{}
	for _, v := range vars {
		byName[wire.MsgStr(v, wire.VarDefFieldName)] = wire.MsgFirst(v, wire.VarDefFieldValue)
	}
	// V1 bindExpectedType keeps the literal's own carrier (only
	// BigFloat retypes): an int literal into an int64 field encodes
	// as a plain IntValue, underscore separators accepted.
	if v := byName["a"]; msgVar(v, wire.VarValueFieldIntValue) != 1000 {
		t.Fatalf("int64-field underscore literal=%v", v)
	}
	if v := byName["b"]; msgVar(v, wire.VarValueFieldIntValue) != 255 {
		t.Fatalf("hex literal=%v want 255", v)
	}
	if v := byName["d"]; wire.MsgStr(v, wire.VarValueFieldStringValue) != "hi\n" {
		t.Fatalf("string escape=%q", wire.MsgStr(v, wire.VarValueFieldStringValue))
	}
	if v := byName["e"]; msgVar(v, 4) != 1 {
		t.Fatalf("bool literal=%v", v)
	}
	if v := byName["h"]; v == nil || msgVar(v, 4) != 0 {
		t.Fatalf("false bool literal must carry BoolValue=0, got %v", v)
	}
	if v := byName["f"]; wire.MsgFirst(v, wire.VarValueFieldBigFloatValue) == nil {
		t.Fatalf("BigFloat literal=%v want BigFloatValue submsg", v)
	}
}
