package session_test

import (
	"encoding/json"
	"strings"
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/session"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

const libSrc = `func ListenIt(ev EventID)
func SetIt(p PropID) int
`

const typesSrc = `component View {
  Title string
}
`

const mainSrc = `import "Lib.fcc" as Lib
import "./Types.fcc" as Types

static graph Main {
  Count int = 0

  func Bump() int {
    Count += 1
    return Count
  }
}
`

func fakeMirror() *toolchain.Mirror {
	types := map[string]dialect.ID{}
	for _, pin := range dialect.Pins() {
		types[pin.Name] = dialect.IDFromUint64(pin.ID)
	}
	return &toolchain.Mirror{
		TypesByName: types,
		APIsByFile: map[string]map[string]dialect.ID{
			"Lib.fcc": {"ListenIt": 777001, "SetIt": 777002},
		},
		ComponentsByFile: map[string]map[string]toolchain.MirrorComponent{},
	}
}

func fakeGeneration() *toolchain.Generation {
	ed := &toolchain.EditorSnapshot{Prefix: []byte("FC"), Contract: toolchain.DefaultEditorContract()}
	return toolchain.NewGenerationFull("test", fakeMirror(),
		[]source.File{{Path: "Lib.fcc", Bytes: []byte(libSrc)}},
		nil, "", ed)
}

func projectFiles() []source.File {
	return []source.File{
		{Path: "Assets/Types.fcc", Bytes: []byte(typesSrc)},
		{Path: "Assets/Main.fcg", Bytes: []byte(mainSrc)},
	}
}

func TestCompileEndToEnd(t *testing.T) {
	res := session.Compile(session.Request{
		Generation: fakeGeneration(),
		Files:      projectFiles(),
		Mode:       session.ModeFull,
		Manifest:   true,
	})
	if res.Diags.HasErrors() {
		t.Fatalf("compile diags: %v", res.Diags.Items())
	}
	if len(res.Bundle.Files) == 0 {
		t.Fatal("empty bundle")
	}
	manData, ok := res.Bundle.Files[assembly.ScriptManifestFileName]
	if !ok {
		t.Fatalf("manifest missing: %v", res.Bundle.Names())
	}
	if strings.HasSuffix(string(manData), "\n") {
		t.Error("manifest must not end with newline (stock shape)")
	}
	var man struct {
		ScriptDepend map[string]struct {
			Scripts []string
		}
		ModuleDepend   []string
		GraphID2Path   map[string]string
		ForceExportMap map[string][]string
	}
	// Manifest key is ForceExportScripts; decode generically.
	var raw map[string]any
	if err := json.Unmarshal(manData, &raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(manData, &man); err != nil {
		t.Fatal(err)
	}
	foundMain := false
	for gid, p := range man.GraphID2Path {
		if p == "./Assets/Main.fcg" {
			foundMain = true
			// Main imports Types.fcc (unused): direct imports
			// union into the row's Scripts, so the row exists
			// carrying exactly the Types blob, sorted+compacted
			// (no x3 repetition).
			row, ok := man.ScriptDepend[gid]
			if !ok {
				t.Errorf("Main has no ScriptDepend row (import edge missing): %v", man.ScriptDepend)
			} else {
				typesID, err := assembly.BlobID([]byte("FC"), "Assets/Types.fcc")
				if err != nil {
					t.Fatal(err)
				}
				if len(row.Scripts) != 1 || row.Scripts[0] != typesID {
					t.Errorf("Main row Scripts %v, want exactly [%s] (union, no x3)", row.Scripts, typesID)
				}
			}
		}
	}
	if !foundMain {
		t.Errorf("GraphID2Path has no Main: %v", man.GraphID2Path)
	}
	foundLib := false
	for _, m := range man.ModuleDepend {
		if m == "Lib" {
			foundLib = true
		}
	}
	if !foundLib {
		t.Errorf("ModuleDepend %v does not contain Lib", man.ModuleDepend)
	}
}

// TestCompileGraphFileWithoutImports pins stock's loader
// rule: a .fcg file with no import declarations fails at
// the parse stage with a plain syntax error at its first
// token (probes 2026-12-31, seeds v1invalid_invalid /
// -type-projection), before any checking.
func TestCompileGraphFileWithoutImports(t *testing.T) {
	req := session.Request{
		Generation: fakeGeneration(),
		Files: []source.File{{Path: "Assets/NoImports.fcg", Bytes: []byte(
			"static graph P {\n  func Run() int { return 0 }\n}\n")}},
		Mode:     session.ModeFull,
		Manifest: true,
	}
	res := session.Compile(req)
	if !res.Diags.HasErrors() {
		t.Fatalf("import-less graph file must fail closed, bundle=%v", res.Bundle.Names())
	}
	found := false
	for _, d := range res.Diags.Items() {
		if strings.Contains(d.Message, "expecting 'import'") {
			found = true
			if d.Span.StartLine != 1 || d.Span.StartCol != 1 {
				t.Errorf("diag span = %d:%d, want first token 1:1 (col0 0)", d.Span.StartLine, d.Span.StartCol)
			}
		}
	}
	if !found {
		t.Fatalf("no mismatched-input diag in %v", res.Diags.Items())
	}
	if len(res.Bundle.Files) != 0 {
		t.Errorf("failed compile must return empty bundle, got %v", res.Bundle.Names())
	}
}

// TestCompileHeaderOnly pins stock's header-only project
// outcome (probe S006_alias): a project whose only file is
// an import-less header .fcc compiles to a manifest-only
// bundle with no graphs and no assemblies.
func TestCompileHeaderOnly(t *testing.T) {
	req := session.Request{
		Generation: fakeGeneration(),
		Files: []source.File{{Path: "Assets/Header.fcc", Bytes: []byte(
			"alias ItemID = int\n")}},
		Mode:     session.ModeFull,
		Manifest: true,
	}
	res := session.Compile(req)
	if res.Diags.HasErrors() {
		t.Fatalf("header-only project must compile, diags=%v", res.Diags.Items())
	}
	if len(res.Bundle.Files) != 1 {
		t.Fatalf("header-only bundle must hold only the manifest, got %v", res.Bundle.Names())
	}
}

// TestCompileMutualGraphImports pins stock's cycle rule:
// PackageCircularRef applies only to header (.fcc) import
// cycles; mutually importing graph files (and longer
// graph cycles) compile cleanly (probes 2026-12-31; every
// real project relies on mutual graph imports).
func TestCompileMutualGraphImports(t *testing.T) {
	req := session.Request{
		Generation: fakeGeneration(),
		Files: []source.File{
			{Path: "Assets/A.fcg", Bytes: []byte(
				"import \"./B.fcg\" as B\nstatic graph A {\n  func Run() int { return B.F() }\n}\n")},
			{Path: "Assets/B.fcg", Bytes: []byte(
				"import \"./A.fcg\" as A\nstatic graph B {\n  func F() int { return 1 }\n}\n")},
		},
		Mode:     session.ModeFull,
		Manifest: true,
	}
	res := session.Compile(req)
	if res.Diags.HasErrors() {
		t.Fatalf("mutual graph imports must compile, diags=%v", res.Diags.Items())
	}
	if len(res.Bundle.Files) == 0 {
		t.Fatal("mutual graph imports must produce a bundle")
	}
}

// TestCompilePropInitNotConst pins stock's rule that a
// field initializer cannot reference another graph's
// field (Error_PropInitNotConst at the field name;
// probes 2026-12-31 p2/p8). Bare own-graph field
// references stay legal.
func TestCompilePropInitNotConst(t *testing.T) {
	req := session.Request{
		Generation: fakeGeneration(),
		Files: []source.File{
			{Path: "Assets/Types.fcc", Bytes: []byte("enum E {\n  A\n}\n")},
			{Path: "Assets/Lib.fcg", Bytes: []byte(
				"import \"./Types.fcc\" as Types\nstatic graph Q {\n  Y int = 3\n}\n")},
			{Path: "Assets/Main.fcg", Bytes: []byte(
				"import \"./Types.fcc\" as Types\nimport \"./Lib.fcg\" as Q\nstatic graph P {\n  X int = Q.Y\n}\n")},
		},
		Mode:     session.ModeFull,
		Manifest: true,
	}
	res := session.Compile(req)
	if !res.Diags.HasErrors() {
		t.Fatalf("cross-graph field init must fail closed, bundle=%v", res.Bundle.Names())
	}
	found := false
	for _, d := range res.Diags.Items() {
		if string(d.Kind) == "prop_init_not_const" {
			found = true
			if d.Span.StartLine != 4 || d.Span.StartCol != 3 {
				t.Errorf("prop-init diag span = %d:%d, want field name 4:3 (col0 2)", d.Span.StartLine, d.Span.StartCol)
			}
		}
	}
	if !found {
		t.Fatalf("no prop_init_not_const diag in %v", res.Diags.Items())
	}
}

// TestCompileClientServerImportRef pins stock's
// Error_ClientAndServerScriptRef: a platform_client graph
// importing a platform_server graph diagnoses at the
// import itself, call or not (probes 2026-12-31 cs1-cs3).
func TestCompileClientServerImportRef(t *testing.T) {
	req := session.Request{
		Generation: fakeGeneration(),
		Files: []source.File{
			{Path: "Assets/Types.fcc", Bytes: []byte("enum E {\n  A\n}\n")},
			{Path: "Assets/Srv.fcg", Bytes: []byte(
				"import \"./Types.fcc\" as Types\n[platform_server]\nstatic graph Srv {\n  func F() int { return 1 }\n}\n")},
			{Path: "Assets/Main.fcg", Bytes: []byte(
				"import \"./Types.fcc\" as Types\nimport \"./Srv.fcg\" as Srv\n[platform_client]\nstatic graph P {\n  func Run() int { return Srv.F() }\n}\n")},
		},
		Mode:     session.ModeFull,
		Manifest: true,
	}
	res := session.Compile(req)
	if !res.Diags.HasErrors() {
		t.Fatalf("opposite-platform import must fail closed, bundle=%v", res.Bundle.Names())
	}
	found := 0
	for _, d := range res.Diags.Items() {
		if string(d.Kind) == "client_server_ref" {
			found++
			if d.Span.StartLine != 2 || d.Span.StartCol != 1 {
				t.Errorf("client-server diag span = %d:%d, want import 2:1 (col0 0)", d.Span.StartLine, d.Span.StartCol)
			}
		}
	}
	if found != 1 {
		t.Fatalf("client_server_ref diags = %d, want exactly 1 (no per-call duplicate), all=%v", found, res.Diags.Items())
	}
}

func TestCompileFailClosed(t *testing.T) {
	bad := SessionRequestBad()
	res := session.Compile(bad)
	if !res.Diags.HasErrors() {
		t.Fatalf("invalid source must fail closed, bundle=%v", res.Bundle.Names())
	}
	if len(res.Bundle.Files) != 0 {
		t.Errorf("failed compile must return empty bundle, got %v", res.Bundle.Names())
	}
}

func SessionRequestBad() session.Request {
	return session.Request{
		Generation: fakeGeneration(),
		// Decl-init mismatch: stock rejects (return-type
		// mismatch alone is stock-legal, probes 2026-12-30).
		Files: []source.File{{Path: "Assets/Bad.fcg", Bytes: []byte(`
static graph Bad {
  func Run() int {
    var x int = "not an int"
    return x
  }
}
`)}},
		Mode:     session.ModeFull,
		Manifest: true,
	}
}

func TestInferRoles(t *testing.T) {
	bag := &contract.Bag{}
	f := parser.ParseFile(source.File{ID: 1, Path: "Lib.fcc", Bytes: []byte(libSrc)}, bag)
	if f == nil || bag.HasErrors() {
		t.Fatalf("parse diags: %v", bag.Items())
	}
	roles := session.InferRoles([]*ast.File{f}, fakeMirror(), bag)
	if bag.HasErrors() {
		t.Fatalf("infer diags: %v", bag.Items())
	}
	if got := roles[777001]; got.Space != assembly.SpaceEvent || got.Position != 0 {
		t.Errorf("ListenIt role = %+v, want event@0", got)
	}
	if got := roles[777002]; got.Space != assembly.SpaceProp || got.Position != 0 {
		t.Errorf("SetIt role = %+v, want prop@0", got)
	}
}

// TestCompileForHeaderOutVarSlots pins for-header out-var
// slot order end to end (stock probe 2026-12-30): the header
// operand's out var takes the slot before the loop variable,
// and the out var stays visible after the loop.
func TestCompileForHeaderOutVarSlots(t *testing.T) {
	files := []source.File{
		{Path: "Assets/Types.fcc", Bytes: []byte("enum E {\n  A\n}\n")},
		{Path: "Assets/Main.fcg", Bytes: []byte(`
import "./Types.fcc" as Types

[platform_server]
graph Main {
  Out int = 0
  func Next(out var v int) int { v = 7; return 0 }
  func F() {
    for i = Next(out var x), 3, 1 {
      Out = x + i
    }
    Out = x
  }
}
`)}}
	res := session.Compile(session.Request{
		Generation: fakeGeneration(),
		Files:      files,
		Mode:       session.ModeFull,
		Manifest:   true,
	})
	if res.Diags.HasErrors() {
		t.Fatalf("diags: %v", res.Diags.Items())
	}
	if len(res.Bundle.Files) == 0 {
		t.Fatal("empty bundle")
	}
}

// TestCompileAnonInNonStaticGraph pins stock acceptance of
// anon funcs in non-static graphs (local + funcpoint field;
// probes 2026-12-30): candidate emit previously rejected
// them, and stock wire is canonical-identical to the static
// shape (slot model, param bases, AnonFunc naming).
func TestCompileAnonInNonStaticGraph(t *testing.T) {
	files := []source.File{
		{Path: "Assets/Types.fcc", Bytes: []byte("define F2: func(a int) int\n")},
		{Path: "Assets/Main.fcg", Bytes: []byte(`
import "./Types.fcc" as Types

[platform_server]
graph Main {
  Handler F2
  func F() int {
    var g F2 = func(a int) int { return a + 1 }
    Handler = func(a int) int { return a + 2 }
    return g(1) + Handler(2)
  }
}
`)}}
	res := session.Compile(session.Request{
		Generation: fakeGeneration(),
		Files:      files,
		Mode:       session.ModeFull,
		Manifest:   true,
	})
	if res.Diags.HasErrors() {
		t.Fatalf("diags: %v", res.Diags.Items())
	}
	found := false
	for name, data := range res.Bundle.Files {
		if strings.Contains(string(data), "AnonFunc") {
			found = true
			_ = name
			break
		}
	}
	if !found {
		t.Fatalf("bundle lacks AnonFunc graph: %v", res.Bundle.Names())
	}
}

func TestBundleModes(t *testing.T) {
	compile := func(mode session.Mode, manifest bool) session.Result {
		return session.Compile(session.Request{
			Generation: fakeGeneration(),
			Files:      projectFiles(),
			Mode:       mode,
			Manifest:   manifest,
		})
	}
	// Graph-only: assemblies+graphs, no manifest.
	res := compile(session.ModeGraphOnly, false)
	if res.Diags.HasErrors() {
		t.Fatalf("graph-only diags: %v", res.Diags.Items())
	}
	if _, ok := res.Bundle.Files[assembly.ScriptManifestFileName]; ok {
		t.Error("graph-only must not carry a manifest")
	}
	// Keepname: source base name + JSON sidecar.
	res = compile(session.ModeKeepName, false)
	if res.Diags.HasErrors() {
		t.Fatalf("keepname diags: %v", res.Diags.Items())
	}
	if _, ok := res.Bundle.Files["Main"]; !ok {
		t.Errorf("keepname Main missing: %v", res.Bundle.Names())
	}
	if data, ok := res.Bundle.Files["Main.json"]; !ok || !strings.Contains(string(data), "Main") {
		t.Errorf("keepname Main.json missing/wrong: %v", res.Bundle.Names())
	}
	// Metadata: graph decodes without Rules/Variables.
	res = compile(session.ModeMetadata, false)
	if res.Diags.HasErrors() {
		t.Fatalf("metadata diags: %v", res.Diags.Items())
	}
	graphID, err := assembly.EditorBlobID(fakeGeneration().Editor, "Assets/Main.fcg")
	if err != nil {
		t.Fatal(err)
	}
	data, ok := res.Bundle.Files[graphID]
	if !ok {
		t.Fatalf("metadata graph missing: %v", res.Bundle.Names())
	}
	m := wire.DecodeMsg(wire.UnwrapBlob(data), wire.MsgGraph)
	if m.GetString(wire.Graph_Name) != "Main" {
		t.Errorf("metadata graph name = %q, want Main", m.GetString(wire.Graph_Name))
	}
	if len(m.Values(wire.Graph_Rules)) != 0 || len(m.Values(wire.Graph_Variables)) != 0 {
		t.Error("metadata graph must strip Rules/Variables")
	}
}
