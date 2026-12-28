package emit

import (
	"testing"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/frontend/parser"
	"craftland/compiler-v2.5/internal/lower"
	"craftland/compiler-v2.5/internal/sema"
	"craftland/compiler-v2.5/internal/source"
	"craftland/compiler-v2.5/internal/toolchain"
	"craftland/compiler-v2.5/internal/wire"
)

const testMirror = `{"FileSpaces":[{"Path":"StdLibrary.fcc","Symbol":{"Components":[{"ID":0,"Name":"object","Props":null},{"ID":2,"Name":"bool","Props":null},{"ID":3,"Name":"int","Props":null},{"ID":4,"Name":"float","Props":null},{"ID":5,"Name":"string","Props":null}],"APIs":[]}}]}`

func testGen(t *testing.T) *toolchain.Generation {
	t.Helper()
	m, err := toolchain.ParseMirror([]byte(testMirror))
	if err != nil { t.Fatal(err) }
	lib := source.File{ID: contract.FileID(1), Path: "libs/StdLibrary.fcc", Digest: contract.SumSHA256([]byte("func NativePrint(s string)\n")), Bytes: []byte("func NativePrint(s string)\n")}
	return toolchain.NewGenerationFromInputs("test", nil, m, []source.File{lib})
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
