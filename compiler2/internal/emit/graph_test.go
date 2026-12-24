package emit_test

import (
	"bytes"
	"flag"
	"os"
	"testing"

	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/emit"
	"craftland/compiler2/internal/ir"
	"craftland/compiler2/internal/testenv"
	"craftland/compiler2/internal/toolchain"
)

func manualGenerationT(t testing.TB) *toolchain.Generation {
	t.Helper()
	return testenv.ManualGeneration(t)
}

var updateGraphGolden = flag.Bool("update-golden", false, "rewrite graph golden bytes")

// TestGraphGoldenBytes pins the encoder's exact output for a fixed
// hand-built graph: any wire-shape drift (field order, markers,
// position formats) fails here before parity even runs.
func TestGraphGoldenBytes(t *testing.T) {
	gen := manualGenerationT(t)
	msg, err := emit.Graph(testInputFromGen(gen), sampleGraphFile())
	if err != nil {
		t.Fatal(err)
	}
	data, err := gen.Codec.Encode(msg)
	if err != nil {
		t.Fatal(err)
	}
	path := "testdata/graph_golden.bin"
	if *updateGraphGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, want) {
		t.Fatalf("graph golden mismatch (%d bytes got, %d want); rerun with -update-golden after reviewing the wire change", len(data), len(want))
	}
}

func BenchmarkGraphEncode(b *testing.B) {
	gen := manualGenerationT(b)
	msg, err := emit.Graph(testInputFromGen(gen), sampleGraphFile())
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := gen.Codec.Encode(msg); err != nil {
			b.Fatal(err)
		}
	}
}

func scalarType(name string, id uint64) ir.TypeRef {
	return ir.TypeRef{Kind: ir.TypeScalar, Head: name, Text: name, Carrier: name, MirrorID: id}
}

func testInputFromGen(gen *toolchain.Generation) emit.Input {
	return emit.Input{
		Opcodes:      gen.Descriptor.Opcodes,
		BinaryOps:    binaryOpsFrom(gen),
		Intrinsics:   gen.Descriptor.Intrinsics,
		CarrierPins:  gen.Descriptor.CarrierPins,
		GenericsTags: gen.Descriptor.GenericsTags,
		LibraryAPIs:  gen.Mirror.APIsByFile,
		DerivedIDs:   map[string]uint64{},
	}
}

func binaryOpsFrom(gen *toolchain.Generation) map[string]emit.BinaryOpSpec {
	out := make(map[string]emit.BinaryOpSpec, len(gen.Descriptor.BinaryOps))
	for token, spec := range gen.Descriptor.BinaryOps {
		out[token] = emit.BinaryOpSpec{Opcode: spec.Opcode, Selector: spec.Selector, SelectorLast: spec.SelectorLast}
	}
	return out
}

func sampleGraphFile() *ir.GraphFile {
	intT := scalarType("int", 3)
	strT := scalarType("string", 7)
	return &ir.GraphFile{
		Path: "Probe.fcg",
		Graph: &ir.GraphIR{
			Name: "Probe", ID: "blob-probe", File: "Probe.fcg", Static: true, Platform: "server",
			Fields: []ir.FieldIR{
				{Name: "Count", Type: intT, Span: contract.Span{Line: 2, Col: 3},
					Init: &ir.Operand{Kind: ir.OpLit, Lit: ir.LitInt, Text: "0", Span: contract.Span{Line: 2, Col: 11}, Type: intT}},
				{Name: "Label", Type: strT, Span: contract.Span{Line: 3, Col: 3}},
			},
			Functions: []*ir.FuncIR{
				{
					Name: "Run", Span: contract.Span{Line: 5, Col: 7}, Result: intT,
					Params: []ir.ParamIR{{Name: "n", Type: intT, Slot: 0, Span: contract.Span{Line: 5, Col: 11}}},
					Body: []ir.Stmt{
						{Kind: ir.StmtLocal, Name: "m", Type: intT, Slot: 1, Span: contract.Span{Line: 6, Col: 9},
							Expr: &ir.Operand{Kind: ir.OpName, Name: "n", IsLocal: true, Slot: 0,
								Span: contract.Span{Line: 6, Col: 13}, DeclSpan: contract.Span{Line: 5, Col: 11}, Type: intT}},
						{Kind: ir.StmtAssign, Op: "+=", Span: contract.Span{Line: 7, Col: 5},
							Target: &ir.Operand{Kind: ir.OpName, Name: "m", IsLocal: true, Slot: 1,
								Span: contract.Span{Line: 7, Col: 5}, DeclSpan: contract.Span{Line: 6, Col: 9}, Type: intT},
							Expr: &ir.Operand{Kind: ir.OpLit, Lit: ir.LitInt, Text: "2", Span: contract.Span{Line: 7, Col: 10}, Type: intT}},
						{Kind: ir.StmtReturn, Span: contract.Span{Line: 8, Col: 5},
							Expr: &ir.Operand{Kind: ir.OpCall, Span: contract.Span{Line: 8, Col: 12}, Type: intT,
								Call: &ir.CallTarget{Kind: ir.CallAPI, Name: "Abs", APIID: 555},
								Args: []*ir.Operand{{Kind: ir.OpName, Name: "m", IsLocal: true, Slot: 1,
									Span: contract.Span{Line: 8, Col: 16}, DeclSpan: contract.Span{Line: 6, Col: 9}, Type: intT}}}},
					},
				},
			},
		},
		Facts: ir.NewFacts(),
	}
}

func TestGraphEncodesFieldsAndFunction(t *testing.T) {
	gen := manualGenerationT(t)
	in := testInputFromGen(gen)
	c := gen.Codec

	msg, err := emit.Graph(in, sampleGraphFile())
	if err != nil {
		t.Fatal(err)
	}
	if msg.Str(compwire.GraphFieldName) != "Probe" || msg.Str(compwire.GraphFieldID) != "blob-probe" {
		t.Fatalf("graph header = %q/%q", msg.Str(compwire.GraphFieldName), msg.Str(compwire.GraphFieldID))
	}
	if d, _ := msg.Var(compwire.GraphFieldDeclare); d != 21 {
		t.Fatalf("declare = %d, want 21 (12 base +1 static +8 server)", d)
	}
	data, err := c.Encode(msg)
	if err != nil {
		t.Fatal(err)
	}
	got := c.Decode(data, "Graph")

	vars := got.Msgs(compwire.GraphFieldVariables)
	if len(vars) != 2 {
		t.Fatalf("variables = %d, want 2", len(vars))
	}
	if vars[0].Str(compwire.VarDefFieldName) != "Count" ||
		vars[0].Str(compwire.VarDefFieldID) != "./Assets/Probe.fcg:2:2" {
		t.Fatalf("Count vardef = %q %q", vars[0].Str(compwire.VarDefFieldName), vars[0].Str(compwire.VarDefFieldID))
	}
	if tid, _ := vars[0].Var(compwire.VarDefFieldTypeID); tid != 3 {
		t.Fatalf("Count typeID = %d", tid)
	}
	if v, _ := vars[0].Msg(compwire.VarDefFieldValue).Var(compwire.VarValueFieldIntValue); v != 0 {
		t.Fatalf("Count default = %d", v)
	}
	// Label has no init: zero value for string carrier.
	labelVal := vars[1].Msg(compwire.VarDefFieldValue)
	if labelVal == nil {
		t.Fatal("Label default missing")
	}
	if s := labelVal.Str(compwire.VarValueFieldStringValue); s != "" {
		t.Fatalf("Label default = %q", s)
	}
	hasStringField := false
	for _, f := range labelVal.Fields {
		if f.Num == compwire.VarValueFieldStringValue && f.Kind == compwire.KStr {
			hasStringField = true
		}
	}
	if !hasStringField {
		t.Fatal("Label default must carry the StringValue field (zero wire)")
	}

	funcs := got.Msgs(compwire.GraphFieldFunctions)
	if len(funcs) != 1 {
		t.Fatalf("functions = %d, want 1", len(funcs))
	}
	fn := funcs[0]
	if fn.Str(compwire.FuncCallerFieldName) != "Run" ||
		fn.Str(compwire.FuncCallerFieldID) != "./Assets/Probe.fcg:5:6" {
		t.Fatalf("func header = %q %q", fn.Str(compwire.FuncCallerFieldName), fn.Str(compwire.FuncCallerFieldID))
	}
	codeBlock, _ := in.Opcodes["CodeBlock"]
	if typ, _ := fn.Var(compwire.FuncCallerFieldType); typ != codeBlock {
		t.Fatalf("func type = %d, want CodeBlock opcode %d", typ, codeBlock)
	}
	if rt, _ := fn.Var(compwire.FuncCallerFieldReturnType); rt != 3 {
		t.Fatalf("func ReturnType = %d, want int pin 3", rt)
	}
	// Params field: IsList of position strings.
	params := fn.Msg(compwire.FuncCallerFieldParams)
	if params == nil {
		t.Fatal("func Params missing")
	}
	if v, _ := params.Var(compwire.VarValueFieldIsList); v != 1 {
		t.Fatalf("Params IsList = %d", v)
	}
	keys := params.Msgs(compwire.VarValueFieldListValue)
	if len(keys) != 1 || keys[0].Str(compwire.VarValueFieldStringValue) != "./Assets/Probe.fcg:5:10" {
		t.Fatalf("param keys = %+v", keys)
	}
	defs := fn.Msgs(compwire.FuncCallerFieldDefParamInfos)
	if len(defs) != 1 {
		t.Fatalf("DefParamInfos = %d, want 1", len(defs))
	}
	if tid, _ := defs[0].Var(compwire.FuncDefParamFieldType); tid != 3 {
		t.Fatalf("DefParam Type = %d", tid)
	}
	if oid, _ := defs[0].Var(compwire.FuncDefParamFieldOutType); oid != 3 {
		t.Fatalf("DefParam OutType = %d", oid)
	}

	body := fn.Msgs(compwire.FuncCallerFieldSubCallerData)
	if len(body) != 3 {
		t.Fatalf("body statements = %d, want 3: %+v", len(body), body)
	}
	// DefLocalVar: params [declPos string, value(GetLocalVarByIndex), boxed type]
	def := body[0]
	if def.Str(compwire.FuncCallerFieldName) != "Invoke DefLocalVar" {
		t.Fatalf("stmt0 = %q", def.Str(compwire.FuncCallerFieldName))
	}
	defParams := def.Msgs(compwire.FuncCallerFieldParams)
	if len(defParams) != 3 {
		t.Fatalf("DefLocalVar params = %d, want 3", len(defParams))
	}
	if defParams[0].Str(compwire.VarValueFieldStringValue) != "./Assets/Probe.fcg:6:8" {
		t.Fatalf("DefLocalVar decl = %q", defParams[0].Str(compwire.VarValueFieldStringValue))
	}
	read := defParams[1].Msg(compwire.VarValueFieldFuncValue)
	if read == nil || read.Str(compwire.FuncCallerFieldName) != "Invoke GetLocalVarByIndex" {
		t.Fatalf("local read = %+v", read)
	}
	readParams := read.Msgs(compwire.FuncCallerFieldParams)
	if v, _ := readParams[0].Var(compwire.VarValueFieldIntValue); v != 0 {
		t.Fatalf("read slot = %d", v)
	}
	if readParams[1].Str(compwire.VarValueFieldStringValue) != "./Assets/Probe.fcg:5:10" {
		t.Fatalf("read decl pos = %q", readParams[1].Str(compwire.VarValueFieldStringValue))
	}
	// Boxed type operand: IsInt64=1 + Int64Value=3 (int pin).
	boxed := defParams[2]
	if v, _ := boxed.Var(compwire.VarValueFieldIsInt64); v != 1 {
		t.Fatalf("boxed IsInt64 = %d", v)
	}
	if v, _ := boxed.Var(compwire.VarValueFieldInt64Value); v != 3 {
		t.Fatalf("boxed type = %d", v)
	}
	// Statement callers carry ReturnType = RetSub marker.
	if rt, _ := def.Var(compwire.FuncCallerFieldReturnType); rt != 18446744073709551614 {
		t.Fatalf("DefLocalVar ReturnType = %d, want RetSub", rt)
	}

	// Compound assign to local: SetLocalVarByIndex [slot, rhs, mode=1 (+), declPos]
	set := body[1]
	if set.Str(compwire.FuncCallerFieldName) != "Invoke SetLocalVarByIndex" {
		t.Fatalf("stmt1 = %q", set.Str(compwire.FuncCallerFieldName))
	}
	setParams := set.Msgs(compwire.FuncCallerFieldParams)
	if len(setParams) != 4 {
		t.Fatalf("SetLocalVarByIndex params = %d, want 4", len(setParams))
	}
	if v, _ := setParams[0].Var(compwire.VarValueFieldIntValue); v != 1 {
		t.Fatalf("set slot = %d", v)
	}
	if v, _ := setParams[1].Var(compwire.VarValueFieldIntValue); v != 2 {
		t.Fatalf("set rhs = %d", v)
	}
	if v, _ := setParams[2].Var(compwire.VarValueFieldIntValue); v != 1 {
		t.Fatalf("set mode = %d, want 1 (Arithmetic +)", v)
	}
	if setParams[3].Str(compwire.VarValueFieldStringValue) != "./Assets/Probe.fcg:6:8" {
		t.Fatalf("set decl pos = %q", setParams[3].Str(compwire.VarValueFieldStringValue))
	}

	// Return of API call: call is FuncVal-wrapped inside ProcessCtlReturn.
	ret := body[2]
	if ret.Str(compwire.FuncCallerFieldName) != "Invoke ProcessCtlReturn" {
		t.Fatalf("stmt2 = %q", ret.Str(compwire.FuncCallerFieldName))
	}
	retParams := ret.Msgs(compwire.FuncCallerFieldParams)
	if len(retParams) != 1 {
		t.Fatalf("return params = %d", len(retParams))
	}
	call := retParams[0].Msg(compwire.VarValueFieldFuncValue)
	if call == nil || call.Str(compwire.FuncCallerFieldName) != "Invoke Abs" {
		t.Fatalf("return call = %+v", call)
	}
	if typ, _ := call.Var(compwire.FuncCallerFieldType); typ != 555 {
		t.Fatalf("call type = %d, want APIID 555", typ)
	}
	if rt, _ := call.Var(compwire.FuncCallerFieldReturnType); rt != 3 {
		t.Fatalf("call ReturnType = %d, want 3", rt)
	}
}

func TestControlShapes(t *testing.T) {
	gen := manualGenerationT(t)
	in := testInputFromGen(gen)
	intT := scalarType("int", 3)

	gf := &ir.GraphFile{
		Path: "Probe.fcg",
		Graph: &ir.GraphIR{
			Name: "Probe", ID: "blob", File: "Probe.fcg", Static: true, Platform: "server",
			Functions: []*ir.FuncIR{
				{
					Name: "Run", Span: contract.Span{Line: 2, Col: 7},
					Body: []ir.Stmt{
						{Kind: ir.StmtIf, Span: contract.Span{Line: 3, Col: 5},
							Expr:     &ir.Operand{Kind: ir.OpLit, Lit: ir.LitBool, Text: "true", Span: contract.Span{Line: 3, Col: 8}},
							Body:     []ir.Stmt{{Kind: ir.StmtBreak, Span: contract.Span{Line: 4, Col: 7}}},
							ElseBody: []ir.Stmt{{Kind: ir.StmtReturn, Span: contract.Span{Line: 6, Col: 7}}},
							ElseSpan: contract.Span{Line: 5, Col: 7}},
						{Kind: ir.StmtFor, Span: contract.Span{Line: 8, Col: 5},
							Vars:  []ir.LoopVarIR{{Name: "i", Slot: 0, Span: contract.Span{Line: 8, Col: 9}}},
							Start: &ir.Operand{Kind: ir.OpLit, Lit: ir.LitInt, Text: "10", Span: contract.Span{Line: 8, Col: 13}, Type: intT},
							End:   &ir.Operand{Kind: ir.OpLit, Lit: ir.LitInt, Text: "1", Span: contract.Span{Line: 8, Col: 17}, Type: intT}},
					},
				},
			},
		},
		Facts: ir.NewFacts(),
	}
	msg, err := emit.Graph(in, gf)
	if err != nil {
		t.Fatal(err)
	}
	data, err := gen.Codec.Encode(msg)
	if err != nil {
		t.Fatal(err)
	}
	got := gen.Codec.Decode(data, "Graph")
	fn := got.Msgs(compwire.GraphFieldFunctions)[0]
	body := fn.Msgs(compwire.FuncCallerFieldSubCallerData)
	if len(body) != 2 {
		t.Fatalf("body = %d, want 2", len(body))
	}
	ifOp := in.Opcodes["ProcessCtlIf"]
	ifc := body[0]
	if typ, _ := ifc.Var(compwire.FuncCallerFieldType); typ != ifOp {
		t.Fatalf("if type = %d, want ProcessCtlIf %d", typ, ifOp)
	}
	if ifc.Str(compwire.FuncCallerFieldID) != "./Assets/Probe.fcg:3:4" {
		t.Fatalf("if id = %q, want stmt span (0-based col)", ifc.Str(compwire.FuncCallerFieldID))
	}
	conds := ifc.Msgs(compwire.FuncCallerFieldParams)
	if len(conds) != 2 {
		t.Fatalf("if params = %d, want 2 conditions (cond + synthesized true)", len(conds))
	}
	if v, _ := conds[1].Var(compwire.VarValueFieldBoolValue); v != 1 {
		t.Fatalf("else condition = %d, want true literal", v)
	}
	blocks := ifc.Msgs(compwire.FuncCallerFieldSubCallerData)
	if len(blocks) != 2 {
		t.Fatalf("if subs = %d, want 2 CodeBlocks", len(blocks))
	}
	if blocks[0].Str(compwire.FuncCallerFieldID) != "./Assets/Probe.fcg:3:7" {
		t.Fatalf("then CodeBlock id = %q, want condition token pos", blocks[0].Str(compwire.FuncCallerFieldID))
	}
	if blocks[1].Str(compwire.FuncCallerFieldID) != "./Assets/Probe.fcg:5:6" {
		t.Fatalf("else CodeBlock id = %q, want else token pos", blocks[1].Str(compwire.FuncCallerFieldID))
	}
	brk := blocks[0].Msgs(compwire.FuncCallerFieldSubCallerData)
	if len(brk) != 1 || brk[0].Str(compwire.FuncCallerFieldName) != "Invoke ProcessCtlBreak" {
		t.Fatalf("break = %+v", brk)
	}
	if rt, _ := brk[0].Var(compwire.FuncCallerFieldReturnType); rt != retSubForTest {
		t.Fatalf("break ReturnType = %d, want RetSub", rt)
	}

	forc := body[1]
	idxOp := in.Opcodes["ProcessCtlForIndex"]
	if typ, _ := forc.Var(compwire.FuncCallerFieldType); typ != idxOp {
		t.Fatalf("for type = %d, want ProcessCtlForIndex %d", typ, idxOp)
	}
	params := forc.Msgs(compwire.FuncCallerFieldParams)
	if len(params) != 4 {
		t.Fatalf("for params = %d, want var pos + start + end + synthesized step", len(params))
	}
	if params[0].Str(compwire.VarValueFieldStringValue) != "./Assets/Probe.fcg:8:8" {
		t.Fatalf("for var pos = %q", params[0].Str(compwire.VarValueFieldStringValue))
	}
	if got, _ := params[3].Var(compwire.VarValueFieldIntValue); got != ^uint64(0) {
		t.Fatalf("synthesized step = %d, want -1 (descending range)", got)
	}
}

const retSubForTest = ^uint64(0) - 1

func TestGraphRejectsUnknownShapes(t *testing.T) {
	gen := manualGenerationT(t)
	in := testInputFromGen(gen)
	gf := sampleGraphFile()
	gf.Graph.Functions[0].Body = []ir.Stmt{
		{Kind: ir.StmtFor, Span: contract.Span{Line: 9, Col: 5},
			Vars:  []ir.LoopVarIR{{Name: "i", Slot: 1, Span: contract.Span{Line: 9, Col: 9}}},
			Start: &ir.Operand{Kind: ir.OpName, Name: "n", IsLocal: true, Slot: 0},
			End:   &ir.Operand{Kind: ir.OpLit, Lit: ir.LitInt, Text: "3"}},
	}
	if _, err := emit.Graph(in, gf); err == nil {
		t.Fatal("two-bound range with non-literal bounds must fail closed (stock rejects it)")
	}
	gf2 := sampleGraphFile()
	gf2.Graph.Functions[0].Body[2].Expr.Args[0].Kind = ir.OpFuncLit
	if _, err := emit.Graph(in, gf2); err == nil {
		t.Fatal("anonymous function operands must fail closed until V4.4")
	}
}
