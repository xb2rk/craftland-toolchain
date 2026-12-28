package lower

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/frontend/parser"
	"craftland/compiler-v2.5/internal/ir"
	"craftland/compiler-v2.5/internal/sema"
	"craftland/compiler-v2.5/internal/source"
	"craftland/compiler-v2.5/internal/toolchain"
)

const testMirror = `{
  "FileSpaces": [
    {"Path": "StdLibrary.fcc", "Symbol": {
      "Components": [
        {"ID": 0, "Name": "object", "Props": null},
        {"ID": 2, "Name": "bool", "Props": null},
        {"ID": 3, "Name": "int", "Props": null},
        {"ID": 4, "Name": "float", "Props": null},
        {"ID": 5, "Name": "string", "Props": null}
      ],
      "APIs": []
    }}
  ]
}`

func testGen(t *testing.T, libs map[string]string) *toolchain.Generation {
	t.Helper()
	m, err := toolchain.ParseMirror([]byte(testMirror))
	if err != nil {
		t.Fatalf("mirror: %v", err)
	}
	names := make([]string, 0, len(libs)+1)
	names = append(names, "StdLibrary.fcc")
	for n := range libs {
		names = append(names, n)
	}
	// deterministic
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] { names[i], names[j] = names[j], names[i] }
		}
	}
	var libFiles []source.File
	for i, n := range names {
		src := libs[n]
		if n == "StdLibrary.fcc" { src = "func NativePrint(s string)\n" }
		libFiles = append(libFiles, source.File{ID: contract.FileID(i + 1), Path: "libs/" + n, Digest: contract.SumSHA256([]byte(src)), Bytes: []byte(src)})
	}
	return toolchain.NewGenerationFromInputs("test", nil, m, libFiles)
}

func srcFile(id int, p, src string) source.File {
	return source.File{ID: contract.FileID(id), Path: p, Digest: contract.SumSHA256([]byte(src)), Bytes: []byte(src)}
}

func parseFiles(files []source.File) []contract.Diagnostic {
	var diags []contract.Diagnostic
	for _, f := range files {
		pf := parser.ParseFile(f)
		diags = append(diags, pf.Diagnostics...)
	}
	return diags
}

func lowerProject(t *testing.T, lib, main string) (Result, *sema.CheckResult) {
	t.Helper()
	gen := testGen(t, map[string]string{"Game.fcc": lib})
	files := []source.File{srcFile(1, "main.fcg", main)}
	if pdiags := parseFiles(files); len(pdiags) != 0 {
		t.Fatalf("parse: %+v", pdiags)
	}
	res := sema.CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema: %+v", res.Diagnostics)
	}
	lr := Lower(res, files)
	return lr, res
}

func TestLowerBasicGraph(t *testing.T) {
	lib := "func Add(a int, b int) int\n"
	main := "import \"Game.fcc\" as Game\ngraph Main {\n  n int = 0\n  func F(x int) int {\n    var y int = Game.Add(x, 1)\n    if y > 0 {\n      return y\n    }\n    return 0\n  }\n}\n"
	lr, _ := lowerProject(t, lib, main)
	if len(lr.Diagnostics) != 0 {
		t.Fatalf("lower diags: %+v", lr.Diagnostics)
	}
	if len(lr.Program.Modules) != 1 {
		t.Fatalf("modules: %d", len(lr.Program.Modules))
	}
	g := lr.Program.Modules[0].Graph
	if g == nil || g.Name != "Main" {
		t.Fatalf("graph: %+v", g)
	}
	if len(g.Vars) != 1 || g.Vars[0].Name != "n" {
		t.Fatalf("vars: %+v", g.Vars)
	}
	if len(g.Funcs) != 1 || g.Funcs[0].Name != "F" {
		t.Fatalf("funcs: %+v", g.Funcs)
	}
}

func TestLowerForAndSwitchAndCallStmt(t *testing.T) {
	lib := "func Log(x int)\n"
	main := "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    for i = 0, 3, 1 {\n      Game.Log(i)\n    }\n    var x int = 1\n    switch x {\n    case 1:\n      x = 2\n    default:\n      x = 0\n    }\n  }\n}\n"
	lr, _ := lowerProject(t, lib, main)
	if len(lr.Diagnostics) != 0 {
		t.Fatalf("lower diags: %+v", lr.Diagnostics)
	}
	fn := lr.Program.Modules[0].Graph.Funcs[0]
	if len(fn.Body) < 3 {
		t.Fatalf("body: %+v", fn.Body)
	}
	if fn.Body[0].Kind != ir.StmtFor || fn.Body[0].For == nil || fn.Body[0].For.Clause == nil {
		t.Fatalf("for: %+v", fn.Body[0])
	}
	if fn.Body[2].Kind != ir.StmtSwitch || fn.Body[2].Switch == nil || len(fn.Body[2].Switch.Cases) != 2 {
		t.Fatalf("switch: %+v", fn.Body[2])
	}
}

func TestLowerCallFactsAttached(t *testing.T) {
	lib := "func Add(a int, b int) int\n"
	main := "import \"Game.fcc\" as Game\ngraph Main {\n  func F() int {\n    return Game.Add(1, 2)\n  }\n}\n"
	lr, res := lowerProject(t, lib, main)
	if len(lr.Diagnostics) != 0 {
		t.Fatalf("lower diags: %+v", lr.Diagnostics)
	}
	ret := lr.Program.Modules[0].Graph.Funcs[0].Body[0]
	if ret.Kind != ir.StmtReturn || ret.Return == nil || ret.Return.Value == nil {
		t.Fatalf("ret: %+v", ret)
	}
	call := ret.Return.Value
	if call.Kind != ir.ExprCall || call.Call == nil || !call.Call.HasTarget {
		t.Fatalf("call fact missing: %+v callFacts=%d", call, len(res.Calls))
	}
	if call.Call.Target.Name != "Add" {
		t.Fatalf("target: %+v", call.Call.Target)
	}
}

func TestLowerRealCorpus(t *testing.T) {
	root := os.Getenv("FC_RELEASE_ROOT")
	projRoot := os.Getenv("FC_PROJECT_ROOT")
	if root == "" || projRoot == "" {
		t.Skip("FC_RELEASE_ROOT/FC_PROJECT_ROOT not set")
	}
	fsys := os.DirFS(root)
	const pin = "655E0099AD23AD1131EC72F846E4D4797BC2848196A2F93FB40A0ACD8E1898BA"
	mirror, _, err := toolchain.LoadMirror(fsys, "BuiltinSymbol.json", pin)
	if err != nil { t.Fatalf("mirror: %v", err) }
	libs, err := toolchain.LoadLibSources(fsys, ".", nil)
	if err != nil { t.Fatalf("libs: %v", err) }
	gen := toolchain.NewGenerationFromInputs("real", nil, mirror, libs)
	if editorRoot := os.Getenv("FC_EDITOR_ROOT"); editorRoot != "" {
		efsys := os.DirFS(editorRoot)
		editorLibs, err := toolchain.LoadEditorSources(efsys, ".", nil)
		if err != nil { t.Fatalf("editor libs: %v", err) }
		stable, _, _, err := toolchain.LoadEditorFingerprint(efsys, "EditorGenSymbol.json")
		if err != nil { t.Fatalf("editor fingerprint: %v", err) }
		editorMirror, _, err := toolchain.LoadEditorMirror(efsys, "EditorGenSymbol.json", "")
		if err != nil { t.Fatalf("editor mirror: %v", err) }
		gen = toolchain.NewGenerationFull("real", nil, mirror, libs, editorLibs, stable, editorMirror)
	}
	var project []source.File
	n := 0
	err = filepath.WalkDir(projRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() { return err }
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".fcg" && ext != ".fcc" { return nil }
		b, err := os.ReadFile(p)
		if err != nil { return err }
		rel, err := filepath.Rel(projRoot, p)
		if err != nil { return err }
		n++
		project = append(project, source.File{ID: contract.FileID(n), Path: filepath.ToSlash(rel), Digest: contract.SumSHA256(b), Bytes: b})
		return nil
	})
	if err != nil { t.Fatalf("walk: %v", err) }
	parsedDiags := parseFiles(project)
	if len(parsedDiags) != 0 {
		t.Fatalf("parse diags: %d (first: %+v)", len(parsedDiags), parsedDiags[0])
	}
	res := sema.CheckWithResult(gen, project)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("sema diags: %d (first: %+v)", len(res.Diagnostics), res.Diagnostics[0])
	}
	lr := Lower(res, project)
	if len(lr.Diagnostics) != 0 {
		t.Fatalf("lower diags: %d (first: %+v)", len(lr.Diagnostics), lr.Diagnostics[0])
	}
	// basic sanity: all graph modules lowered
	graphs := 0
	for _, m := range lr.Program.Modules {
		if m.Kind == ir.ModuleGraph {
			graphs++
			if m.Graph == nil { t.Fatalf("nil graph module: %s", m.Path) }
		}
	}
	t.Logf("lowered %d modules (%d graphs)", len(lr.Program.Modules), graphs)
}


func TestLowerCoversCoreConstructs(t *testing.T) {
	lib := "func Log(x int)\n"
	main := "import \"Game.fcc\" as Game\ngraph Main {\n  n int = 0\n  func Work(xs List<int>, m Map<string, int>) int {\n    var i int = 0\n    i += 1\n    i++\n    for k, v in m {\n      Game.Log(v)\n    }\n    while i < 10 {\n      i = i + 1\n      break\n    }\n    var l List<int> = List<int>{1, 2}\n    var mm Map<string, int> = Map<string, int>{\"a\": 1}\n    return xs[0]\n  }\n}\n"
	lr, _ := lowerProject(t, lib, main)
	if len(lr.Diagnostics) != 0 { t.Fatalf("lower diags: %+v", lr.Diagnostics) }
	g := lr.Program.Modules[0].Graph
	if g == nil { t.Fatalf("nil graph") }
	fn := g.Funcs[0]
	var hasForRange, hasWhile, hasBreak, hasCompound, hasInc bool
	for _, st := range fn.Body {
		switch st.Kind {
		case ir.StmtFor:
			if st.For != nil && st.For.Range != nil { hasForRange = true }
		case ir.StmtWhile:
			hasWhile = true
		case ir.StmtCompoundAssign:
			hasCompound = true
		case ir.StmtIncDec:
			hasInc = true
		}
		if st.Kind == ir.StmtWhile && st.While != nil {
			for _, b := range st.While.Body { if b.Kind == ir.StmtBreak { hasBreak = true } }
		}
	}
	if !hasForRange || !hasWhile || !hasBreak || !hasCompound || !hasInc {
		t.Fatalf("missing constructs range=%v while=%v break=%v compound=%v inc=%v", hasForRange, hasWhile, hasBreak, hasCompound, hasInc)
	}
}

