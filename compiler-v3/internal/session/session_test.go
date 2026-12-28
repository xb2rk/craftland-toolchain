package session

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v3/internal/assembly"
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/toolchain"
)

func TestCompile_S002_GenerateMode_StockShape(t *testing.T) {
	release := os.Getenv("FC_RELEASE_ROOT")
	if release == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			t.Skip("no LOCALAPPDATA")
		}
		release = filepath.Join(local, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
	}
	if _, err := os.Stat(filepath.Join(release, "BuiltinSymbol.json")); err != nil {
		t.Skip("release not found")
	}
	editorDir := `D:\Craftland Projects\PlantsVsZombiesFCC\Temp\UGCLanguage\editorGen`
	if _, err := os.Stat(filepath.Join(editorDir, "EditorGenSymbol.json")); err != nil {
		t.Skip("editor snapshot not found")
	}
	root := filepath.Clean(filepath.Join("..", "..", "..", "lab", "stock-oracle", "fixtures", "S002_for"))
	if _, err := os.Stat(filepath.Join(root, "Graph.fcg")); err != nil {
		t.Skip("fixture not found")
	}

	res, err := Compile(context.Background(), Options{
		InputDirs:    []string{root},
		DisplayRoots: []string{"./Assets"},
		OutputDir:    t.TempDir(),
		EditorGenDir: editorDir,
		SymbolPath:   "EditorGenSymbol.json",
		ReleaseRoot:  release,
		Generate:     true,
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(res.Diagnostics) > 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	man := res.Bundle.Files[assembly.ManifestName]
	if len(man) == 0 {
		t.Fatalf("missing manifest, files=%v", res.Bundle.Names())
	}
	var m assembly.ScriptManifest
	if err := json.Unmarshal(man, &m); err != nil {
		t.Fatalf("manifest json: %v\n%s", err, man)
	}
	if len(m.ModuleDepend) != 1 || m.ModuleDepend[0] != "StdLibrary" {
		t.Fatalf("ModuleDepend=%v", m.ModuleDepend)
	}
	if len(m.ScriptDepend) != 0 {
		t.Fatalf("ScriptDepend=%v", m.ScriptDepend)
	}
	const wantID = "u61z4Fw9Li9Bc3NldHMvR3JhcGguZmNn"
	if m.GraphID2Path[wantID] != "./Assets/Graph.fcg" {
		t.Fatalf("GraphID2Path=%v", m.GraphID2Path)
	}
	if _, ok := res.Bundle.Files[wantID]; !ok {
		t.Fatalf("missing blob %s; names=%v", wantID, res.Bundle.Names())
	}
}

func TestCompile_S002_KeepNameMode(t *testing.T) {
	release := os.Getenv("FC_RELEASE_ROOT")
	if release == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			t.Skip("no LOCALAPPDATA")
		}
		release = filepath.Join(local, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
	}
	if _, err := os.Stat(filepath.Join(release, "BuiltinSymbol.json")); err != nil {
		t.Skip("release not found")
	}
	editorDir := `D:\Craftland Projects\PlantsVsZombiesFCC\Temp\UGCLanguage\editorGen`
	if _, err := os.Stat(filepath.Join(editorDir, "EditorGenSymbol.json")); err != nil {
		t.Skip("editor snapshot not found")
	}
	root := filepath.Clean(filepath.Join("..", "..", "..", "lab", "stock-oracle", "fixtures", "S002_for"))
	if _, err := os.Stat(filepath.Join(root, "Graph.fcg")); err != nil {
		t.Skip("fixture not found")
	}
	res, err := Compile(context.Background(), Options{
		InputDirs:    []string{root},
		DisplayRoots: []string{"./Assets"},
		OutputDir:    t.TempDir(),
		EditorGenDir: editorDir,
		SymbolPath:   "EditorGenSymbol.json",
		ReleaseRoot:  release,
		KeepName:     true,
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(res.Diagnostics) > 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	if _, ok := res.Bundle.Files[assembly.ManifestName]; ok {
		t.Fatalf("keep-name mode must not emit manifest: %v", res.Bundle.Names())
	}
	if _, ok := res.Bundle.Files["Graph"]; !ok {
		t.Fatalf("missing Graph blob: %v", res.Bundle.Names())
	}
	if _, ok := res.Bundle.Files["Graph.json"]; !ok {
		t.Fatalf("missing Graph.json: %v", res.Bundle.Names())
	}
}

func TestCompile_S002_MetadataMode(t *testing.T) {
	release := os.Getenv("FC_RELEASE_ROOT")
	if release == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			t.Skip("no LOCALAPPDATA")
		}
		release = filepath.Join(local, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
	}
	if _, err := os.Stat(filepath.Join(release, "BuiltinSymbol.json")); err != nil {
		t.Skip("release not found")
	}
	editorDir := `D:\Craftland Projects\PlantsVsZombiesFCC\Temp\UGCLanguage\editorGen`
	if _, err := os.Stat(filepath.Join(editorDir, "EditorGenSymbol.json")); err != nil {
		t.Skip("editor snapshot not found")
	}
	root := filepath.Clean(filepath.Join("..", "..", "..", "lab", "stock-oracle", "fixtures", "S002_for"))
	if _, err := os.Stat(filepath.Join(root, "Graph.fcg")); err != nil {
		t.Skip("fixture not found")
	}
	res, err := Compile(context.Background(), Options{
		InputDirs:    []string{root},
		DisplayRoots: []string{"./Assets"},
		OutputDir:    t.TempDir(),
		EditorGenDir: editorDir,
		SymbolPath:   "EditorGenSymbol.json",
		ReleaseRoot:  release,
		Metadata:     true,
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(res.Diagnostics) > 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	if _, ok := res.Bundle.Files[assembly.ManifestName]; ok {
		t.Fatalf("metadata mode must not emit manifest: %v", res.Bundle.Names())
	}
	const wantID = "u61z4Fw9Li9Bc3NldHMvR3JhcGguZmNn"
	if _, ok := res.Bundle.Files[wantID]; !ok {
		t.Fatalf("missing id blob %s; names=%v", wantID, res.Bundle.Names())
	}
	if len(res.Bundle.Files) != 1 {
		t.Fatalf("metadata mode should emit only blob, got %v", res.Bundle.Names())
	}
}

func TestCollectModules_KeepsLibraryWhenProjectStemCollides_Runnable(t *testing.T) {
	release := os.Getenv("FC_RELEASE_ROOT")
	if release == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			t.Skip("no LOCALAPPDATA")
		}
		release = filepath.Join(local, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
	}
	libBytes, err := os.ReadFile(filepath.Join(release, "StdLibrary.fcc"))
	if err != nil {
		t.Skip("StdLibrary.fcc not found")
	}
	gen := toolchain.NewGeneration("t", dialect.OB56Descriptor())
	gen.Libs = []source.File{{ID: 1, Path: "StdLibrary.fcc", Bytes: libBytes, Digest: contract.SumSHA256(libBytes)}}

	projMain := []byte("import \"StdLibrary.fcc\" as StdLibrary\n\nstatic graph Main {\n  func F() {\n    var x int = 1\n  }\n}\n")
	// Same basename stem as library module, but different project file path.
	projCollision := []byte("type Dummy = int\n")
	project := []source.File{
		{ID: 1, Path: "Main.fcg", Bytes: projMain, Digest: contract.SumSHA256(projMain)},
		{ID: 2, Path: "unused/StdLibrary.fcc", Bytes: projCollision, Digest: contract.SumSHA256(projCollision)},
	}
	ix, _ := sema.Build(gen, project)
	mods := collectModules(project, ix)
	found := false
	for _, m := range mods {
		if m == "StdLibrary" {
			found = true
		}
	}
	if !found {
		t.Fatalf("ModuleDepend missing StdLibrary: %v", mods)
	}
}

func TestCompile_ModuleDepend_KeepsLibraryWhenProjectStemCollides(t *testing.T) {
	release := os.Getenv("FC_RELEASE_ROOT")
	if release == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			t.Skip("no LOCALAPPDATA")
		}
		release = filepath.Join(local, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
	}
	if _, err := os.Stat(filepath.Join(release, "BuiltinSymbol.json")); err != nil {
		t.Skip("release not found")
	}
	editorDir := os.Getenv("FC_EDITOR_GEN_DIR")
	if editorDir == "" {
		t.Skip("FC_EDITOR_GEN_DIR not set")
	}
	if _, err := os.Stat(filepath.Join(editorDir, "EditorGenSymbol.json")); err != nil {
		t.Skip("editor snapshot not found")
	}
	root := t.TempDir()
	graph := "import \"StdLibrary.fcc\" as StdLibrary\n\nstatic graph Main {\n  func F() {\n    var x int = 1\n  }\n}\n"
	if err := os.WriteFile(filepath.Join(root, "Graph.fcg"), []byte(graph), 0o644); err != nil {
		t.Fatal(err)
	}
	// Same basename stem as imported library module; must NOT suppress ModuleDepend.
	if err := os.WriteFile(filepath.Join(root, "StdLibrary.fcc"), []byte("declare module StdLibrary {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Compile(context.Background(), Options{
		InputDirs:    []string{root},
		DisplayRoots: []string{"./Assets"},
		OutputDir:    t.TempDir(),
		EditorGenDir: editorDir,
		SymbolPath:   "EditorGenSymbol.json",
		ReleaseRoot:  release,
		Generate:     true,
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(res.Diagnostics) > 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	man := res.Bundle.Files[assembly.ManifestName]
	var m assembly.ScriptManifest
	if err := json.Unmarshal(man, &m); err != nil {
		t.Fatalf("manifest json: %v", err)
	}
	found := false
	for _, name := range m.ModuleDepend {
		if name == "StdLibrary" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("ModuleDepend missing StdLibrary: %v", m.ModuleDepend)
	}
}

func TestWriteBundle_DoesNotDeleteFixedOldSibling(t *testing.T) {
	parent := t.TempDir()
	outDir := filepath.Join(parent, "out")
	oldFixed := outDir + ".old"
	if err := os.Mkdir(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(outDir, "stale.txt")
	if err := os.WriteFile(stale, []byte("previous output"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(oldFixed, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(oldFixed, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteBundle(outDir, assembly.Bundle{Files: map[string][]byte{"a": []byte("1")}}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(outDir, "a")); err != nil || string(got) != "1" {
		t.Fatalf("new output = %q, err = %v", got, err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("previous output should be replaced, stat error = %v", err)
	}
	got, err := os.ReadFile(sentinel)
	if err != nil {
		t.Fatalf("fixed .old sibling was removed: %v", err)
	}
	if string(got) != "keep" {
		t.Fatalf("sentinel changed: %q", got)
	}
}

func TestCompile_TupleLiteral_ContextualAndDuplicate_Runnable(t *testing.T) {
	release := os.Getenv("FC_RELEASE_ROOT")
	if release == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			t.Skip("no LOCALAPPDATA")
		}
		release = filepath.Join(local, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
	}
	if _, err := os.Stat(filepath.Join(release, "BuiltinSymbol.json")); err != nil {
		t.Skip("release not found")
	}
	editorDir := t.TempDir()
	editorJSON := `{"NameSpace":{"Name":"AAAA","UIDSeed":100074},"FileSpaces":[{"Path":"EditorGenLib.fcc","Symbol":{"Components":[],"Enums":[],"Events":[],"APIs":[]}}]}`
	if err := os.WriteFile(filepath.Join(editorDir, "EditorGenSymbol.json"), []byte(editorJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	// Core: contextual unnamed tuple literal compiles (missing field uses default by declaration order).
	rootOK := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootOK, "Types.fcc"), []byte("tuple Pair {\n  First int\n  Second int\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainOK := "import \"./Types.fcc\" as Types\n\nstatic graph Main {\n  func F() Types.Pair {\n    var x Types.Pair = {First = 11}\n    return x\n  }\n}\n"
	if err := os.WriteFile(filepath.Join(rootOK, "Main.fcg"), []byte(mainOK), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Compile(context.Background(), Options{
		InputDirs: []string{rootOK}, DisplayRoots: []string{"./Assets"}, OutputDir: t.TempDir(),
		EditorGenDir: editorDir, SymbolPath: "EditorGenSymbol.json", ReleaseRoot: release, Generate: true,
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(res.Diagnostics) > 0 {
		t.Fatalf("unexpected diags: %+v", res.Diagnostics)
	}

	// Edge/false-positive: duplicate tuple field must be rejected.
	rootBad := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootBad, "Types.fcc"), []byte("tuple Pair {\n  First int\n  Second int\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainBad := "import \"./Types.fcc\" as Types\n\nstatic graph Main {\n  func F() Types.Pair {\n    var x Types.Pair = {First = 1, First = 2}\n    return x\n  }\n}\n"
	if err := os.WriteFile(filepath.Join(rootBad, "Main.fcg"), []byte(mainBad), 0o644); err != nil {
		t.Fatal(err)
	}
	resBad, err := Compile(context.Background(), Options{
		InputDirs: []string{rootBad}, DisplayRoots: []string{"./Assets"}, OutputDir: t.TempDir(),
		EditorGenDir: editorDir, SymbolPath: "EditorGenSymbol.json", ReleaseRoot: release, Generate: true,
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(resBad.Diagnostics) == 0 {
		t.Fatalf("expected duplicate tuple field diagnostic")
	}
}

func TestCompile_ElementEnumValueIDs_Runnable(t *testing.T) {
	release := os.Getenv("FC_RELEASE_ROOT")
	if release == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			t.Skip("no LOCALAPPDATA")
		}
		release = filepath.Join(local, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
	}
	if _, err := os.Stat(filepath.Join(release, "BuiltinSymbol.json")); err != nil {
		t.Skip("release not found")
	}
	editorDir := t.TempDir()
	editorJSON := `{"NameSpace":{"Name":"AAAA","UIDSeed":100074},"FileSpaces":[{"Path":"EditorGenLib.fcc","Symbol":{"Components":[],"Enums":[],"Events":[],"APIs":[]}}]}`
	if err := os.WriteFile(filepath.Join(editorDir, "EditorGenSymbol.json"), []byte(editorJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	types := "[element int]\nenum ScoreType {\n  A = 1\n  B = 2\n}\n"
	if err := os.WriteFile(filepath.Join(root, "Types.fcc"), []byte(types), 0o644); err != nil {
		t.Fatal(err)
	}
	main := "import \"./Types.fcc\" as Types\n\nstatic graph Main {\n  func F() int {\n    var x int = Types.ScoreType.A\n    return x\n  }\n}\n"
	if err := os.WriteFile(filepath.Join(root, "Main.fcg"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Compile(context.Background(), Options{
		InputDirs: []string{root}, DisplayRoots: []string{"./Assets"}, OutputDir: t.TempDir(),
		EditorGenDir: editorDir, SymbolPath: "EditorGenSymbol.json", ReleaseRoot: release, Generate: true,
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(res.Diagnostics) > 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	man := res.Bundle.Files[assembly.ManifestName]
	var m assembly.ScriptManifest
	if err := json.Unmarshal(man, &m); err != nil {
		t.Fatalf("manifest json: %v", err)
	}
	if len(m.ElementEnumValueIDs) == 0 {
		t.Fatalf("ElementEnumValueIDs empty; manifest=%s", string(man))
	}
	found := false
	for _, raw := range m.ElementEnumValueIDs {
		var vals []any
		if err := json.Unmarshal(raw, &vals); err != nil {
			t.Fatalf("decode element enum values: %v", err)
		}
		for _, v := range vals {
			if n, ok := v.(float64); ok && n == 1 {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("expected element enum value 1 in manifest: %s", string(man))
	}
}

func TestCompile_ProjectEventDecl_EmitsAssemblyAndScriptDep_Runnable(t *testing.T) {
	release := os.Getenv("FC_RELEASE_ROOT")
	if release == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			t.Skip("no LOCALAPPDATA")
		}
		release = filepath.Join(local, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
	}
	if _, err := os.Stat(filepath.Join(release, "BuiltinSymbol.json")); err != nil {
		t.Skip("release not found")
	}
	editorDir := t.TempDir()
	editorJSON := `{
  "NameSpace": {"Name": "AAAA", "UIDSeed": 100074},
  "FileSpaces": [
    {"Path": "EditorGenLib.fcc", "Symbol": {
      "Components": [],
      "Enums": [],
      "Events": [],
      "APIs": []
    }}
  ]
}`
	if err := os.WriteFile(filepath.Join(editorDir, "EditorGenSymbol.json"), []byte(editorJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Events.fcc"), []byte("event MyEvt()\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	main := "import \"./Events.fcc\" as Events\n\nstatic graph Main {\n  event Events.MyEvt() {\n    return\n  }\n}\n"
	if err := os.WriteFile(filepath.Join(root, "Main.fcg"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Compile(context.Background(), Options{
		InputDirs:    []string{root},
		DisplayRoots: []string{"./Assets"},
		OutputDir:    t.TempDir(),
		EditorGenDir: editorDir,
		SymbolPath:   "EditorGenSymbol.json",
		ReleaseRoot:  release,
		Generate:     true,
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(res.Diagnostics) > 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}

	// Discover ids from manifest.
	man := res.Bundle.Files[assembly.ManifestName]
	var m assembly.ScriptManifest
	if err := json.Unmarshal(man, &m); err != nil {
		t.Fatalf("manifest json: %v", err)
	}
	var eventsID, mainID string
	for id, p := range m.GraphID2Path {
		switch p {
		case "./Assets/Events.fcc":
			eventsID = id
		case "./Assets/Main.fcg":
			mainID = id
		}
	}
	if eventsID == "" || mainID == "" {
		t.Fatalf("missing ids in manifest: %+v", m.GraphID2Path)
	}
	if _, ok := res.Bundle.Files[eventsID+".fccb"]; !ok {
		t.Fatalf("missing .fccb for Events.fcc; names=%v", res.Bundle.Names())
	}
	row, ok := m.ScriptDepend[mainID]
	if !ok {
		t.Fatalf("missing row for Main: %+v", m.ScriptDepend)
	}
	found := false
	for _, s := range row.Scripts {
		if s == eventsID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("Main row missing Events.fcc script dep: %+v", row)
	}
	if string(row.EventItems) == "null" || string(row.EventItems) == "[]" {
		t.Fatalf("Main row missing EventItems: %+v", row)
	}
}

func TestCompile_ProjectEventDecl_EmitsAssemblyAndScriptDep(t *testing.T) {
	release := os.Getenv("FC_RELEASE_ROOT")
	if release == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			t.Skip("no LOCALAPPDATA")
		}
		release = filepath.Join(local, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
	}
	if _, err := os.Stat(filepath.Join(release, "BuiltinSymbol.json")); err != nil {
		t.Skip("release not found")
	}
	editorDir := os.Getenv("FC_EDITOR_GEN_DIR")
	if editorDir == "" {
		t.Skip("FC_EDITOR_GEN_DIR not set")
	}
	if _, err := os.Stat(filepath.Join(editorDir, "EditorGenSymbol.json")); err != nil {
		t.Skip("editor snapshot not found")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Events.fcc"), []byte("event MyEvt()\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	main := "import \"./Events.fcc\" as Events\n\nstatic graph Main {\n  event Events.MyEvt() {\n    return\n  }\n}\n"
	if err := os.WriteFile(filepath.Join(root, "Main.fcg"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Compile(context.Background(), Options{
		InputDirs:    []string{root},
		DisplayRoots: []string{"./Assets"},
		OutputDir:    t.TempDir(),
		EditorGenDir: editorDir,
		SymbolPath:   "EditorGenSymbol.json",
		ReleaseRoot:  release,
		Generate:     true,
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(res.Diagnostics) > 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	eventsID := assembly.GraphID("./Assets/Events.fcc", mustReadEditorPrefix(t, editorDir))
	if _, ok := res.Bundle.Files[eventsID+".fccb"]; !ok {
		t.Fatalf("missing .fccb for Events.fcc; names=%v", res.Bundle.Names())
	}
	man := res.Bundle.Files[assembly.ManifestName]
	var m assembly.ScriptManifest
	if err := json.Unmarshal(man, &m); err != nil {
		t.Fatalf("manifest json: %v", err)
	}
	mainID := assembly.GraphID("./Assets/Main.fcg", mustReadEditorPrefix(t, editorDir))
	row, ok := m.ScriptDepend[mainID]
	if !ok {
		t.Fatalf("missing row for Main: %+v", m.ScriptDepend)
	}
	found := false
	for _, s := range row.Scripts {
		if s == eventsID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("Main row missing Events.fcc script dep: %+v", row)
	}
	if string(row.EventItems) == "null" || string(row.EventItems) == "[]" {
		t.Fatalf("Main row missing EventItems: %+v", row)
	}
}

func TestWriteBundle_ReplacesStaleOutput(t *testing.T) {
	parent := t.TempDir()
	outDir := filepath.Join(parent, "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(outDir, "stale.txt")
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteBundle(outDir, assembly.Bundle{Files: map[string][]byte{"new.txt": []byte("new")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale file should be removed, err=%v", err)
	}
	got, err := os.ReadFile(filepath.Join(outDir, "new.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new" {
		t.Fatalf("new file=%q", got)
	}
}

func mustReadEditorPrefix(t *testing.T, editorDir string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(editorDir, "EditorGenSymbol.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Prefix []byte `json:"Prefix"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Prefix
}
