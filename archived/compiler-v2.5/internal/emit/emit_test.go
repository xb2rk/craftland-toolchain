package emit

import (
	"strings"
	"testing"

	"craftland/compiler-v2.5/internal/alloc"
	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/frontend/parser"
	"craftland/compiler-v2.5/internal/lower"
	"craftland/compiler-v2.5/internal/sema"
	"craftland/compiler-v2.5/internal/source"
	"craftland/compiler-v2.5/internal/toolchain"
	"craftland/compiler-v2.5/internal/wire"
)

const testMirror = `{"FileSpaces":[{"Path":"StdLibrary.fcc","Symbol":{"Components":[{"ID":0,"Name":"object","Props":null},{"ID":2,"Name":"bool","Props":null},{"ID":3,"Name":"int","Props":null},{"ID":4,"Name":"float","Props":null},{"ID":5,"Name":"string","Props":null},{"ID":6,"Name":"Vector3","Props":null},{"ID":159,"Name":"Vector2","Props":null},{"ID":200,"Name":"List<object>","Props":null}],"APIs":[{"ID":42,"Name":"NativePrint"},{"ID":500,"Name":"GetReplicationData"},{"ID":501,"Name":"SetReplicationData"}]}},{"Path":"Math.fcc","Symbol":{"Components":[],"APIs":[{"ID":100,"Name":"GetX"},{"ID":101,"Name":"GetY"},{"ID":102,"Name":"GetZ"},{"ID":103,"Name":"SetX"},{"ID":104,"Name":"SetY"},{"ID":105,"Name":"SetZ"},{"ID":106,"Name":"NewVector3"},{"ID":107,"Name":"NewVector2"},{"ID":110,"Name":"Vector2GetX"},{"ID":111,"Name":"Vector2GetY"}]}},{"Path":"List.fcc","Symbol":{"Components":[],"APIs":[{"ID":300,"Name":"ListGetElement"},{"ID":301,"Name":"ListSetElement"}]}}]}`

func testGen(t *testing.T) *toolchain.Generation {
	t.Helper()
	m, err := toolchain.ParseMirror([]byte(testMirror))
	if err != nil { t.Fatal(err) }
	lib := source.File{ID: contract.FileID(1), Path: "libs/StdLibrary.fcc", Digest: contract.SumSHA256([]byte("func NativePrint(s string)\n")), Bytes: []byte("func NativePrint(s string)\n")}
	listLibSrc := "func ListGetElement(xs List<object>, i int) object\nfunc ListSetElement(xs List<object>, i int, v object)\n"
	listLib := source.File{ID: contract.FileID(2), Path: "libs/List.fcc", Digest: contract.SumSHA256([]byte(listLibSrc)), Bytes: []byte(listLibSrc)}
	return toolchain.NewGenerationFromInputs("test", nil, m, []source.File{lib, listLib})
}
func srcFile(id int, p, src string) source.File { return source.File{ID: contract.FileID(id), Path: p, Digest: contract.SumSHA256([]byte(src)), Bytes: []byte(src)} }

func TestEmitBasicGraph(t *testing.T) {
	gen := testGen(t)
	files := []source.File{srcFile(1, "main.fcg", "graph Main {\n  n int = 1\n  func F() {\n  }\n}\n")}
	pf := parser.ParseFile(files[0])
	if len(pf.Diagnostics) != 0 { t.Fatalf("parse: %+v", pf.Diagnostics) }
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 { t.Fatalf("sema: %+v", res.Diagnostics) }
	lr := lower.Lower(res, files)
	if len(lr.Diagnostics) != 0 { t.Fatalf("lower: %+v", lr.Diagnostics) }
	er := Emit(lr.Program, gen)
	if len(er.Diagnostics) != 0 { t.Fatalf("emit: %+v", er.Diagnostics) }
	if len(er.Graphs) != 1 { t.Fatalf("graphs=%d", len(er.Graphs)) }
	g := er.Graphs[0]
	if wire.MsgStr(g, wire.GraphFieldName) != "Main" { t.Fatalf("name=%q", wire.MsgStr(g, wire.GraphFieldName)) }
	vars := wire.MsgList(g, wire.GraphFieldVariables)
	if len(vars) != 1 || wire.MsgStr(vars[0], wire.VarDefFieldName) != "n" { t.Fatalf("vars=%v", vars) }
}

// P7-A: positions must be the real name-token positions, never fabricated
// (":0:0" for fields, func-col+index for params). Declare value must follow
// the [platform_client] decorator (V1 graphDeclareValue).
func TestEmitRealPositionsAndPlatform(t *testing.T) {
	gen := testGen(t)
	src := "[platform_client]\ngraph Main {\n  n int = 1\n  func F(x int) int {\n    return x\n  }\n}\n"
	files := []source.File{srcFile(1, "main.fcg", src)}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	if len(er.Diagnostics) != 0 {
		t.Fatalf("emit: %+v", er.Diagnostics)
	}
	g := er.Graphs[0]
	// [platform_client] graph: declare = 12 (no +8, not static).
	if v, ok := wire.MsgVar(g, 6); !ok || v != 12 {
		t.Fatalf("declare=%d ok=%v, want 12", v, ok)
	}
	vars := wire.MsgList(g, wire.GraphFieldVariables)
	if len(vars) != 1 {
		t.Fatalf("vars=%d", len(vars))
	}
	// Field `n` name token: line 3, col 3.
	if pos := wire.MsgStr(vars[0], wire.VarDefFieldID); pos != "./Assets/main.fcg:3:3" {
		t.Fatalf("vardef pos=%q, want ./Assets/main.fcg:3:3", pos)
	}
	fns := wire.MsgList(g, wire.GraphFieldFunctions)
	if len(fns) != 1 {
		t.Fatalf("fns=%d", len(fns))
	}
	// Func name token `F`: line 4, col 8 ("  func F(").
	if pos := wire.MsgStr(fns[0], wire.FuncCallerFieldID); pos != "./Assets/main.fcg:4:8" {
		t.Fatalf("func pos=%q, want ./Assets/main.fcg:4:8", pos)
	}
	// Param positions list (f4 = ListVal of position strings): `x` at 4:10.
	params := wire.MsgFirst(fns[0], wire.FuncCallerFieldParams)
	if params == nil {
		t.Fatal("missing params ListVal")
	}
	items := wire.MsgList(params, wire.VarValueFieldListValue)
	if len(items) != 1 || wire.MsgStr(items[0], wire.VarValueFieldStringValue) != "./Assets/main.fcg:4:10" {
		t.Fatalf("param pos items=%+v", items)
	}
	// int result type from mirror (testMirror int id=3): f9 must be 3, not 0.
	if v, ok := wire.MsgVar(fns[0], wire.FuncCallerFieldReturnType); !ok || v != 3 {
		t.Fatalf("return type=%d ok=%v, want 3", v, ok)
	}
}

// P7-B: builtin (mirror API id), local call, compound-assign modes and
// void-return shape follow the V1 audit (P7-AUDIT.md §§1-2).
func TestEmitCallsAndCompound(t *testing.T) {
	gen := testGen(t)
	src := "import \"StdLibrary.fcc\" as StdLibrary\n" +
		"graph Main {\n" +
		"  func G(n int) int {\n" +
		"    var y int = n + 1\n" +
		"    y += 2\n" +
		"    y++\n" +
		"    StdLibrary.NativePrint(\"hi\")\n" +
		"    return Helper(y)\n" +
		"  }\n" +
		"  func Helper(x int) int {\n" +
		"    return x * 2\n" +
		"  }\n" +
		"}\n"
	files := []source.File{srcFile(1, "main.fcg", src)}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	if len(er.Diagnostics) != 0 {
		t.Fatalf("emit: %+v", er.Diagnostics)
	}
	g := er.Graphs[0]
	fns := wire.MsgList(g, wire.GraphFieldFunctions)
	if len(fns) != 2 {
		t.Fatalf("fns=%d", len(fns))
	}
	body := wire.MsgList(fns[0], wire.FuncCallerFieldSubCallerData)
	byName := map[string]*wire.Msg{}
	var sets []*wire.Msg
	for _, s := range body {
		byName[wire.MsgStr(s, wire.FuncCallerFieldName)] = s
		if wire.MsgStr(s, wire.FuncCallerFieldName) == "Invoke SetLocalVarByIndex" {
			sets = append(sets, s)
		}
	}
	// y += 2 and y++ both lower to SetLocalVarByIndex with mode 1 (+).
	if len(sets) != 2 {
		t.Fatalf("setlocal count=%d body=%d", len(sets), len(body))
	}
	for _, s := range sets {
		params := wire.MsgList(s, wire.FuncCallerFieldParams)
		mode, ok := wire.MsgVar(params[2], wire.VarValueFieldIntValue)
		if !ok || mode != 1 {
			t.Fatalf("compound mode=%d ok=%v, want 1", mode, ok)
		}
	}
	// Builtin call: type is the mirror API id, f1 is the qualifier pos.
	np, ok := byName["Invoke NativePrint"]
	if !ok {
		t.Fatalf("NativePrint caller missing: %v", byName)
	}
	if typ, _ := wire.MsgVar(np, wire.FuncCallerFieldType); typ != 42 {
		t.Fatalf("NativePrint type=%d, want 42", typ)
	}
	if pos := wire.MsgStr(np, wire.FuncCallerFieldID); pos != "./Assets/main.fcg:7:5" {
		t.Fatalf("NativePrint f1=%q, want qualifier pos ./Assets/main.fcg:7:5", pos)
	}
	// Return of local call: FuncVal(Invoke Helper, 1014) with decl pos param.
	ret := byName["Invoke ProcessCtlReturn"]
	retParams := wire.MsgList(ret, wire.FuncCallerFieldParams)
	if len(retParams) != 1 {
		t.Fatalf("return params=%d, want 1", len(retParams))
	}
	helper := wire.MsgFirst(retParams[0], wire.VarValueFieldFuncValue)
	if helper == nil {
		t.Fatal("return value is not a FuncVal call")
	}
	if wire.MsgStr(helper, wire.FuncCallerFieldName) != "Invoke Helper" {
		t.Fatalf("helper name=%q", wire.MsgStr(helper, wire.FuncCallerFieldName))
	}
	if typ, _ := wire.MsgVar(helper, wire.FuncCallerFieldType); typ != 1014 {
		t.Fatalf("helper type=%d, want 1014", typ)
	}
	hparams := wire.MsgList(helper, wire.FuncCallerFieldParams)
	if len(hparams) != 2 || wire.MsgStr(hparams[0], wire.VarValueFieldStringValue) != "./Assets/main.fcg:10:8" {
		t.Fatalf("helper params=%+v, want decl pos ./Assets/main.fcg:10:8 first", hparams)
	}
	// Helper result type int (mirror id 3) on f9.
	if v, ok := wire.MsgVar(helper, wire.FuncCallerFieldReturnType); !ok || v != 3 {
		t.Fatalf("helper f9=%d ok=%v, want 3", v, ok)
	}
}

// P7-B: void return always has exactly one (empty) param and no f9;
// numeric for infers step +1 from literal bounds; if/else emits one
// condition param per arm with literal-true for the else arm.
func TestEmitReturnForIfShapes(t *testing.T) {
	gen := testGen(t)
	src := "graph Main {\n" +
		"  func V() {\n" +
		"    return\n" +
		"  }\n" +
		"  func L() {\n" +
		"    for i = 0, 10 {\n" +
		"    }\n" +
		"  }\n" +
		"  func M(b bool) int {\n" +
		"    if b {\n" +
		"      return 1\n" +
		"    } else {\n" +
		"      return 2\n" +
		"    }\n" +
		"  }\n" +
		"}\n"
	files := []source.File{srcFile(1, "main.fcg", src)}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	g := er.Graphs[0]
	fns := wire.MsgList(g, wire.GraphFieldFunctions)
	find := func(name string) *wire.Msg {
		for _, f := range fns {
			if wire.MsgStr(f, wire.FuncCallerFieldName) == name {
				return f
			}
		}
		return nil
	}
	// Void return.
	vBody := wire.MsgList(find("V"), wire.FuncCallerFieldSubCallerData)
	if len(vBody) != 1 || wire.MsgStr(vBody[0], wire.FuncCallerFieldName) != "Invoke ProcessCtlReturn" {
		t.Fatalf("V body=%+v", vBody)
	}
	rp := wire.MsgList(vBody[0], wire.FuncCallerFieldParams)
	if len(rp) != 1 || len(rp[0].V) != 0 {
		t.Fatalf("void return params=%+v, want one empty VarValue", rp)
	}
	if _, has := wire.MsgVar(vBody[0], wire.FuncCallerFieldReturnType); has {
		t.Fatal("void return must not carry f9")
	}
	// Numeric for: [iterPos, start, end, step=1], flat body subs.
	lBody := wire.MsgList(find("L"), wire.FuncCallerFieldSubCallerData)
	if len(lBody) != 1 || wire.MsgStr(lBody[0], wire.FuncCallerFieldName) != "Invoke ProcessCtlForIndex" {
		t.Fatalf("L body=%+v", lBody)
	}
	lp := wire.MsgList(lBody[0], wire.FuncCallerFieldParams)
	if len(lp) != 4 {
		t.Fatalf("for params=%d, want 4", len(lp))
	}
	if step, _ := wire.MsgVar(lp[3], wire.VarValueFieldIntValue); step != 1 {
		t.Fatalf("inferred step=%d, want 1", step)
	}
	// If/else: two condition params (second is literal true), two CodeBlocks.
	mBody := wire.MsgList(find("M"), wire.FuncCallerFieldSubCallerData)
	if len(mBody) != 1 || wire.MsgStr(mBody[0], wire.FuncCallerFieldName) != "Invoke ProcessCtlIf" {
		t.Fatalf("M body=%+v", mBody)
	}
	ip := wire.MsgList(mBody[0], wire.FuncCallerFieldParams)
	if len(ip) != 2 {
		t.Fatalf("if params=%d, want 2 (cond + else-true)", len(ip))
	}
	if bv, _ := wire.MsgVar(ip[1], 4); bv != 1 {
		t.Fatalf("else cond bool=%d, want literal true (1)", bv)
	}
	subs := wire.MsgList(mBody[0], wire.FuncCallerFieldSubCallerData)
	if len(subs) != 2 {
		t.Fatalf("if subs=%d, want 2 CodeBlocks", len(subs))
	}
}

// Vector axis reads on typed values lower through the Math.fcc
// intrinsic getters (V1 vector_expr.go).
func TestEmitVectorAxisRead(t *testing.T) {
	gen := testGen(t)
	src := "graph Main {\n" +
		"  p Vector3\n" +
		"  func F() float {\n" +
		"    var home Vector3 = p\n" +
		"    return home.Y + p.X\n" +
		"  }\n" +
		"}\n"
	files := []source.File{srcFile(1, "main.fcg", src)}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	if len(er.Diagnostics) != 0 {
		t.Fatalf("emit: %+v", er.Diagnostics)
	}
	g := er.Graphs[0]
	fns := wire.MsgList(g, wire.GraphFieldFunctions)
	body := wire.MsgList(fns[0], wire.FuncCallerFieldSubCallerData)
	ret := body[len(body)-1]
	rp := wire.MsgList(ret, wire.FuncCallerFieldParams)
	arith := wire.MsgFirst(rp[0], wire.VarValueFieldFuncValue)
	if arith == nil {
		t.Fatal("return is not an arithmetic FuncVal")
	}
	params := wire.MsgList(arith, wire.FuncCallerFieldParams)
	// Params are [left, selector, right]; both sides are axis getters.
	for i, want := range map[int]string{0: "Invoke GetY", 2: "Invoke GetX"} {
		getter := wire.MsgFirst(params[i], wire.VarValueFieldFuncValue)
		if getter == nil || wire.MsgStr(getter, wire.FuncCallerFieldName) != want {
			t.Fatalf("operand %d getter=%+v, want %s", i, getter, want)
		}
	}
}

func TestEmitVectorAxisParam(t *testing.T) {
	gen := testGen(t)
	src := "graph Main {\n" +
		"  func F(at Vector3) float {\n" +
		"    var v Vector3 = Vector3{at.X, at.Y, at.Z}\n" +
		"    return v.Y\n" +
		"  }\n" +
		"}\n"
	files := []source.File{srcFile(1, "main.fcg", src)}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	if len(er.Diagnostics) != 0 {
		t.Fatalf("emit: %+v", er.Diagnostics)
	}
}

// Funcpoint values: a static graph's named func used as a value lowers
// to {ListValue:[emptyRecv, graphID, slot], IsFuncPoint=1}; calling a
// funcpoint field is an indirect invoke (55).
func TestEmitFuncPointValue(t *testing.T) {
	gen := testGen(t)
	src := "static graph Main {\n" +
		"  cb func (x int) int = nil\n" +
		"  func A(x int) int { return x }\n" +
		"  func B(x int) int { return x + 1 }\n" +
		"  func Use() int {\n" +
		"    cb = B\n" +
		"    return cb(3)\n" +
		"  }\n" +
		"}\n"
	files := []source.File{srcFile(1, "main.fcg", src)}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	if len(er.Diagnostics) != 0 {
		t.Fatalf("emit: %+v", er.Diagnostics)
	}
	g := er.Graphs[0]
	fns := wire.MsgList(g, wire.GraphFieldFunctions)
	var use *wire.Msg
	for _, f := range fns {
		if wire.MsgStr(f, wire.FuncCallerFieldName) == "Use" {
			use = f
		}
	}
	body := wire.MsgList(use, wire.FuncCallerFieldSubCallerData)
	assign := body[0]
	if wire.MsgStr(assign, wire.FuncCallerFieldName) != "Invoke SetSelfGraphProperty" {
		t.Fatalf("assign caller=%q", wire.MsgStr(assign, wire.FuncCallerFieldName))
	}
	params := wire.MsgList(assign, wire.FuncCallerFieldParams)
	rhs := params[1]
	if v, _ := wire.MsgVar(rhs, wire.VarValueFieldIsFuncPoint); v != 1 {
		t.Fatalf("IsFuncPoint=%d, want 1", v)
	}
	items := wire.MsgList(rhs, wire.VarValueFieldListValue)
	if len(items) != 3 {
		t.Fatalf("funcpoint items=%d, want 3", len(items))
	}
	if s := wire.MsgStr(items[1], wire.VarValueFieldStringValue); s != "own://./Assets/main.fcg" {
		t.Fatalf("funcpoint graph=%q", s)
	}
	if slot, _ := wire.MsgVar(items[2], wire.VarValueFieldIntValue); slot != 1 {
		t.Fatalf("funcpoint slot=%d, want 1 (B is the 2nd func)", slot)
	}
	// cb(3): indirect invoke 55.
	ret := body[len(body)-1]
	rp := wire.MsgList(ret, wire.FuncCallerFieldParams)
	call := wire.MsgFirst(rp[0], wire.VarValueFieldFuncValue)
	if call == nil {
		t.Fatal("cb(3) is not a FuncVal call")
	}
	if typ, _ := wire.MsgVar(call, wire.FuncCallerFieldType); typ != 55 {
		t.Fatalf("cb call type=%d, want 55 (invoke func value)", typ)
	}
}

// A bare graph name used as a value lowers to its registration ID
// string (V1 bindGraphRef operand shape).
func TestEmitGraphRefValue(t *testing.T) {
	gen := testGen(t)
	files := []source.File{
		srcFile(1, "main.fcg", "graph Main {\n  func G() object {\n    return Other\n  }\n}\n"),
		srcFile(2, "other.fcg", "graph Other {\n}\n"),
	}
	res := sema.CheckWithResult(gen, files)
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	if len(er.Diagnostics) != 0 {
		t.Fatalf("emit: %+v", er.Diagnostics)
	}
	fns := wire.MsgList(er.Graphs[0], wire.GraphFieldFunctions)
	body := wire.MsgList(fns[0], wire.FuncCallerFieldSubCallerData)
	rp := wire.MsgList(body[0], wire.FuncCallerFieldParams)
	if s := wire.MsgStr(rp[0], wire.VarValueFieldStringValue); s != "own://./Assets/other.fcg" {
		t.Fatalf("graph ref=%q, want own://./Assets/other.fcg", s)
	}
}

// Import-alias graph access: `globalEntity<Alias>.field` reads and
// `globalEntity<Alias>.Func(...)` calls resolve through the alias to
// the target graph's declarations (sema facts, no name matching in emit).
func TestEmitAliasGraphAccess(t *testing.T) {
	gen := testGen(t)
	files := []source.File{
		srcFile(2, "guide.fcg", "graph Guide {\n  f int = 7\n  func Hi(x int) int { return x }\n}\n"),
		srcFile(1, "main.fcg", "import \"./guide.fcg\" as GuideAlias\ngraph Main {\n  func F() int {\n    var v int = globalEntity<GuideAlias>.f\n    return globalEntity<GuideAlias>.Hi(v)\n  }\n}\n"),
	}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	if len(er.Diagnostics) != 0 {
		t.Fatalf("emit: %+v", er.Diagnostics)
	}
	var main *wire.Msg
	for _, g := range er.Graphs {
		if wire.MsgStr(g, wire.GraphFieldName) == "Main" {
			main = g
		}
	}
	fns := wire.MsgList(main, wire.GraphFieldFunctions)
	body := wire.MsgList(fns[0], wire.FuncCallerFieldSubCallerData)
	// var v = GetGraphProperty(globalEntity, guideID, fieldPos)
	decl := body[0]
	dp := wire.MsgList(decl, wire.FuncCallerFieldParams)
	get := wire.MsgFirst(dp[1], wire.VarValueFieldFuncValue)
	if get == nil || wire.MsgStr(get, wire.FuncCallerFieldName) != "Invoke GetGraphProperty" {
		t.Fatalf("init getter=%+v, want GetGraphProperty", get)
	}
	gp := wire.MsgList(get, wire.FuncCallerFieldParams)
	if s := wire.MsgStr(gp[1], wire.VarValueFieldStringValue); s != "own://./Assets/guide.fcg" {
		t.Fatalf("graph id=%q", s)
	}
	if s := wire.MsgStr(gp[2], wire.VarValueFieldStringValue); s != "./Assets/guide.fcg:2:3" {
		t.Fatalf("field pos=%q, want ./Assets/guide.fcg:2:3", s)
	}
	// return Hi(v): invoke graph func 1012 with decl pos.
	ret := body[len(body)-1]
	rp := wire.MsgList(ret, wire.FuncCallerFieldParams)
	call := wire.MsgFirst(rp[0], wire.VarValueFieldFuncValue)
	if call == nil {
		t.Fatal("return is not a FuncVal call")
	}
	if typ, _ := wire.MsgVar(call, wire.FuncCallerFieldType); typ != 1012 {
		t.Fatalf("Hi call type=%d, want 1012", typ)
	}
	cp := wire.MsgList(call, wire.FuncCallerFieldParams)
	if s := wire.MsgStr(cp[2], wire.VarValueFieldStringValue); s != "./Assets/guide.fcg:3:8" {
		t.Fatalf("decl pos=%q, want ./Assets/guide.fcg:3:8", s)
	}
}

func TestEmitVector2InferredLocal(t *testing.T) {
	gen := testGen(t)
	src := "graph Main {\n" +
		"  func G() Vector2 { return Vector2{1, 2} }\n" +
		"  func F() float {\n" +
		"    var v = G()\n" +
		"    return v.X\n" +
		"  }\n" +
		"}\n"
	files := []source.File{srcFile(1, "main.fcg", src)}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	if len(er.Diagnostics) != 0 {
		t.Fatalf("emit: %+v", er.Diagnostics)
	}
	g := er.Graphs[0]
	fns := wire.MsgList(g, wire.GraphFieldFunctions)
	var f *wire.Msg
	for _, fn := range fns {
		if wire.MsgStr(fn, wire.FuncCallerFieldName) == "F" {
			f = fn
		}
	}
	body := wire.MsgList(f, wire.FuncCallerFieldSubCallerData)
	ret := body[len(body)-1]
	rp := wire.MsgList(ret, wire.FuncCallerFieldParams)
	getter := wire.MsgFirst(rp[0], wire.VarValueFieldFuncValue)
	if getter == nil || wire.MsgStr(getter, wire.FuncCallerFieldName) != "Invoke Vector2GetX" {
		t.Fatalf("getter=%+v, want Invoke Vector2GetX", getter)
	}
	if typ, _ := wire.MsgVar(getter, wire.FuncCallerFieldType); typ != 110 {
		t.Fatalf("getter type=%d, want 110", typ)
	}
}

// Tuple literals lower in declaration order (missing fields take the
// declared zero), and alias-typed locals store as object (V1
// storageTypeIDFor decision list).
func TestEmitTupleAndAlias(t *testing.T) {
	m, err := toolchain.ParseMirror([]byte(testMirror))
	if err != nil {
		t.Fatal(err)
	}
	libStd := source.File{ID: contract.FileID(9), Path: "libs/StdLibrary.fcc", Digest: contract.SumSHA256([]byte("func NativePrint(s string)\n")), Bytes: []byte("func NativePrint(s string)\n")}
	libGame := source.File{ID: contract.FileID(10), Path: "libs/Game.fcc", Digest: contract.SumSHA256([]byte("alias+tuple")), Bytes: []byte("alias MyInt = int\ntuple Pair {\n  a int\n  b string = \"x\"\n}\n")}
	gen := toolchain.NewGenerationFromInputs("test", nil, m, []source.File{libStd, libGame})
	src := "import \"StdLibrary.fcc\" as StdLibrary\n" +
		"import \"Game.fcc\" as Game\n" +
		"graph Main {\n" +
		"  func F() object {\n" +
		"    var n MyInt = 3\n" +
		"    var p Pair = Pair{b = \"y\"}\n" +
		"    return p.a\n" +
		"  }\n" +
		"}\n"
	files := []source.File{srcFile(1, "main.fcg", src)}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	if len(er.Diagnostics) != 0 {
		t.Fatalf("emit: %+v", er.Diagnostics)
	}
	g := er.Graphs[0]
	fns := wire.MsgList(g, wire.GraphFieldFunctions)
	body := wire.MsgList(fns[0], wire.FuncCallerFieldSubCallerData)
	// DefLocalVar for n: type operand is boxed 0 (object) — value field
	// present with IsInt64=1 and no Int64Value (BoxedInt64Value(0) shape
	// is built by hand here: IsInt64 only).
	declN := body[0]
	dp := wire.MsgList(declN, wire.FuncCallerFieldParams)
	typeOp := dp[2]
	if v, _ := wire.MsgVar(typeOp, wire.VarValueFieldIsInt64); v != 1 {
		t.Fatalf("alias type operand IsInt64=%d, want 1", v)
	}
	if _, has := wire.MsgVar(typeOp, wire.VarValueFieldInt64Value); has {
		t.Fatal("alias storage must be object (0), not int")
	}
	// Tuple literal: ListVal [0 (a default), "y" (b override)].
	declP := body[1]
	pp := wire.MsgList(declP, wire.FuncCallerFieldParams)
	tup := pp[1]
	items := wire.MsgList(tup, wire.VarValueFieldListValue)
	if len(items) != 2 {
		t.Fatalf("tuple items=%d, want 2", len(items))
	}
	if v, _ := wire.MsgVar(items[0], wire.VarValueFieldIntValue); v != 0 {
		t.Fatalf("tuple a=%d, want 0", v)
	}
	if s := wire.MsgStr(items[1], wire.VarValueFieldStringValue); s != "y" {
		t.Fatalf("tuple b=%q, want y", s)
	}
	// p.a read: ListGetElement via mirror in List.fcc? Not in fixture —
	// at minimum it must not panic; diagnostics are acceptable here.
	_ = body
}

// Anonymous funcs in static graphs register after named funcs
// (slot = namedCount + index) and lower as funcpoint values; calling
// the local is an indirect invoke.
func TestEmitAnonFunc(t *testing.T) {
	gen := testGen(t)
	src := "static graph Main {\n" +
		"  func Use() int {\n" +
		"    var cb = func(x int) int { return x + 1 }\n" +
		"    return cb(2)\n" +
		"  }\n" +
		"}\n"
	files := []source.File{srcFile(1, "main.fcg", src)}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	if len(er.Diagnostics) != 0 {
		t.Fatalf("emit: %+v", er.Diagnostics)
	}
	g := er.Graphs[0]
	fns := wire.MsgList(g, wire.GraphFieldFunctions)
	if len(fns) != 2 {
		t.Fatalf("funcs=%d, want named Use + 1 anon", len(fns))
	}
	anon := fns[1]
	if name := wire.MsgStr(anon, wire.FuncCallerFieldName); !strings.HasPrefix(name, "AnonFunc:") {
		t.Fatalf("anon name=%q", name)
	}
	body := wire.MsgList(fns[0], wire.FuncCallerFieldSubCallerData)
	decl := body[0]
	dp := wire.MsgList(decl, wire.FuncCallerFieldParams)
	fp := dp[1]
	if v, _ := wire.MsgVar(fp, wire.VarValueFieldIsFuncPoint); v != 1 {
		t.Fatalf("anon init IsFuncPoint=%d, want 1", v)
	}
	items := wire.MsgList(fp, wire.VarValueFieldListValue)
	if slot, _ := wire.MsgVar(items[2], wire.VarValueFieldIntValue); slot != 1 {
		t.Fatalf("anon slot=%d, want 1 (after 1 named func)", slot)
	}
}

// Indexed compound assignment captures base/key into $modify temps
// (only when not literal), reads, combines, writes plain.
func TestEmitIndexedCompound(t *testing.T) {
	gen := testGen(t)
	src := "import \"List.fcc\" as List\n" +
		"graph Main {\n" +
		"  func F(xs List<int>, i int) int {\n" +
		"    xs[i] += 5\n" +
		"    return xs[i]\n" +
		"  }\n" +
		"}\n"
	files := []source.File{srcFile(1, "main.fcg", src)}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	if len(er.Diagnostics) != 0 {
		t.Fatalf("emit: %+v", er.Diagnostics)
	}
	g := er.Graphs[0]
	fns := wire.MsgList(g, wire.GraphFieldFunctions)
	body := wire.MsgList(fns[0], wire.FuncCallerFieldSubCallerData)
	// Two DefLocalVar temps (base, key) then ListSetElement write.
	var names []string
	for _, s := range body {
		names = append(names, wire.MsgStr(s, wire.FuncCallerFieldName))
	}
	want := []string{"Invoke DefLocalVar", "Invoke DefLocalVar", "Invoke ListSetElement", "Invoke ProcessCtlReturn"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("body=%v, want %v", names, want)
	}
	write := body[2]
	wp := wire.MsgList(write, wire.FuncCallerFieldParams)
	if len(wp) != 3 {
		t.Fatalf("write params=%d, want 3", len(wp))
	}
}

// Project-header component property write: the prop ID comes from
// the allocator (no mirror/editor ID), receiver via entity-generic.
func TestEmitProjectComponentPropertyWrite(t *testing.T) {
	m, err := toolchain.ParseMirror([]byte(testMirror))
	if err != nil {
		t.Fatal(err)
	}
	stdLibSrc := "func NativePrint(s string)\n"
	stdLib := source.File{ID: contract.FileID(9), Path: "libs/StdLibrary.fcc", Digest: contract.SumSHA256([]byte(stdLibSrc)), Bytes: []byte(stdLibSrc)}
	gen := toolchain.NewGenerationFromInputs("test", nil, m, []source.File{stdLib})
	files := []source.File{
		srcFile(2, "Contracts/CustomComponent.fcc", "import \"StdLibrary.fcc\" as StdLibrary\ncomponent ZombieStateComp {\n  IsFocused bool = false\n  CurrentHP int = 0\n}\n"),
		srcFile(1, "main.fcg", "import \"StdLibrary.fcc\" as StdLibrary\nimport \"./Contracts/CustomComponent.fcc\" as CustomComponent\ngraph Main {\n  func F() {\n    thisEntity<ZombieStateComp>.IsFocused = true\n  }\n}\n"),
	}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := lower.Lower(res, files)
	er := EmitWithAlloc(lr.Program, gen, alloc.Allocate(res.Index, gen))
	if len(er.Diagnostics) != 0 {
		t.Fatalf("emit: %+v", er.Diagnostics)
	}
	g := er.Graphs[0]
	fns := wire.MsgList(g, wire.GraphFieldFunctions)
	body := wire.MsgList(fns[0], wire.FuncCallerFieldSubCallerData)
	if len(body) != 1 || wire.MsgStr(body[0], wire.FuncCallerFieldName) != "Invoke SetReplicationData" {
		t.Fatalf("body=%+v", body)
	}
	params := wire.MsgList(body[0], wire.FuncCallerFieldParams)
	if len(params) != 4 {
		t.Fatalf("params=%d, want 4", len(params))
	}
	if pid, ok := wire.MsgVar(params[1], wire.VarValueFieldInt64Value); !ok || pid <= 100000 {
		t.Fatalf("prop id=%d ok=%v, want allocated > floor", pid, ok)
	}
}

func TestEmitFunctionBodySlice(t *testing.T) {
	gen := testGen(t)
	files := []source.File{srcFile(1, "main.fcg", "graph Main {\n  func F(x int) int {\n    var y int = x + 1\n    if y > 0 {\n      return y\n    }\n    return 0\n  }\n}\n")}
	pf := parser.ParseFile(files[0])
	if len(pf.Diagnostics) != 0 { t.Fatalf("parse: %+v", pf.Diagnostics) }
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 { t.Fatalf("sema: %+v", res.Diagnostics) }
	lr := lower.Lower(res, files)
	er := Emit(lr.Program, gen)
	// P7 is still incomplete: this test locks the current structural slice only.
	// Unsupported categories must be reported as diagnostics (not silent wrong wire).
	if len(er.Graphs) != 1 { t.Fatalf("graphs=%d diags=%+v", len(er.Graphs), er.Diagnostics) }
	g := er.Graphs[0]
	fns := wire.MsgList(g, wire.GraphFieldFunctions)
	if len(fns) != 1 { t.Fatalf("fns=%d", len(fns)) }
	body := wire.MsgList(fns[0], wire.FuncCallerFieldSubCallerData)
	if len(body) < 2 { t.Fatalf("body=%d diags=%+v", len(body), er.Diagnostics) }
	// Return lowering is evidence-mapped (V1 opcode 1006). Other stmt kinds may still be unsupported.
	last := body[len(body)-1]
	if wire.MsgStr(last, wire.FuncCallerFieldName) != "Invoke ProcessCtlReturn" {
		t.Fatalf("last stmt name=%q", wire.MsgStr(last, wire.FuncCallerFieldName))
	}
}
