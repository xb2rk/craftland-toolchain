package compiler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"craftland/compiler/contract"
	wire "craftland/compiler/internal/compwire"
)

func runStockCompiler(t *testing.T, work, compilerPath string) ([]byte, error) {
	t.Helper()
	cmd := exec.Command(compilerPath,
		"-i", "Assets", "-o", "compiled",
		"-e", "EditorGen", "-s", filepath.Join("EditorGen", "EditorGenSymbol.json"),
		"-g", "-bnd", "-----------boundary-----------")
	cmd.Dir = work
	return cmd.CombinedOutput()
}

func assembleParityWorkspace(t *testing.T, fixture, editorGen string) string {
	t.Helper()
	return assembleParityWorkspaceRoot(t, fixtureRoot(t, fixture), editorGen)
}

func assembleParityWorkspaceRoot(t *testing.T, root, editorGen string) string {
	t.Helper()
	work := t.TempDir()
	if err := copyDir(filepath.Join(root, "Assets"), filepath.Join(work, "Assets")); err != nil {
		t.Fatal(err)
	}
	if err := copyDir(editorGen, filepath.Join(work, "EditorGen")); err != nil {
		t.Fatal(err)
	}
	return work
}

func TestParityMiniWithStock(t *testing.T) {
	compilerPath, toolchainDir := testToolchain(t)
	editorGen := realEditorGen(t)
	work := assembleParityWorkspace(t, "mini", editorGen)
	assertParityWithStock(t, work, compilerPath, toolchainDir)
}

func assertParityWithStock(t *testing.T, work, compilerPath, toolchainDir string) {
	t.Helper()
	if out, err := runStockCompiler(t, work, compilerPath); err != nil {
		t.Fatalf("stock compiler rejected workspace: %v\n%s", err, out)
	}
	in := loadInputsAt(t, work, filepath.Join(work, "EditorGen"), compilerPath, toolchainDir)
	bundle, err := NewBackend().Compile(context.Background(), in, contract.CompileOptions{Workers: 4})
	if err != nil {
		t.Fatalf("emitter failed: %v", err)
	}
	if !bundle.Validation.Valid {
		t.Fatalf("validator rejected emitter bundle: %+v", bundle.Validation)
	}
	report, err := CompareOutputs(ParityRequest{
		AssetsDir:    filepath.Join(work, "Assets"),
		EditorGenDir: filepath.Join(work, "EditorGen"),
		CompilerPath: compilerPath,
		ToolchainDir: toolchainDir,
		StockDir:     filepath.Join(work, "compiled"),
		EmitterFiles: bundle.Files,
	})
	if err != nil {
		t.Fatalf("canonical parity compare: %v", err)
	}
	if !report.Equal() {
		t.Fatalf("canonical parity diff: %s", report.Summary())
	}
}

func TestParityProjectWithStock(t *testing.T) {
	project := os.Getenv("FC_TEST_PROJECT")
	if project == "" {
		t.Skip("set FC_TEST_PROJECT to a Studio project for T2 project parity")
	}
	compilerPath, toolchainDir := testToolchain(t)
	editorGen := os.Getenv("FC_TEST_EDITORGEN")
	if editorGen == "" {
		editorGen = filepath.Join(project, "Temp", "UGCLanguage", "editorGen")
	}
	work := stageProjectSources(t, filepath.Join(project, "Assets"), editorGen)
	assertParityWithStock(t, work, compilerPath, toolchainDir)
}

func stageProjectSources(t *testing.T, assets, editorGen string) string {
	t.Helper()
	work := t.TempDir()
	err := filepath.WalkDir(assets, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".fcc", ".fcg", ".fcgt":
		default:
			return nil
		}
		rel, err := filepath.Rel(assets, path)
		if err != nil {
			return err
		}
		target := filepath.Join(work, "Assets", rel)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := copyDir(editorGen, filepath.Join(work, "EditorGen")); err != nil {
		t.Fatal(err)
	}
	return work
}

func TestParityCorpusWithStock(t *testing.T) {
	compilerPath, toolchainDir := testToolchain(t)
	editorGen := realEditorGen(t)
	corpusRoot, err := filepath.Abs(filepath.Join("..", "..", "testdata", "corpus"))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(corpusRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		entry := entry
		t.Run(entry.Name(), func(t *testing.T) {
			work := assembleParityWorkspaceRoot(t, filepath.Join(corpusRoot, entry.Name()), editorGen)
			assertParityWithStock(t, work, compilerPath, toolchainDir)
		})
	}
}

func TestParityImplicitEnumsWithStock(t *testing.T) {
	compilerPath, toolchainDir := testToolchain(t)
	editorGen := realEditorGen(t)
	work := assembleParityWorkspace(t, "enums", editorGen)
	if out, err := runStockCompiler(t, work, compilerPath); err != nil {
		t.Fatalf("stock compiler rejected enums fixture: %v\n%s", err, out)
	}
	in := loadInputsAt(t, work, filepath.Join(work, "EditorGen"), compilerPath, toolchainDir)
	bundle, err := NewBackend().Compile(context.Background(), in, contract.CompileOptions{Workers: 2})
	if err != nil {
		t.Fatalf("emitter failed: %v", err)
	}
	if !bundle.Validation.Valid {
		t.Fatalf("validator rejected emitter bundle: %+v", bundle.Validation)
	}

	stockDir := filepath.Join(work, "compiled")
	stockManifest := readManifestForTest(t, filepath.Join(stockDir, "ScriptManifest.json"))
	candManifest := readManifestForTestBytes(t, bundle.Files[scriptManifestFileName])
	wantEnums := canonicalElementEnums(t, stockManifest.ElementEnumValueIDs)
	gotEnums := canonicalElementEnums(t, candManifest.ElementEnumValueIDs)
	if !reflect.DeepEqual(gotEnums, wantEnums) {
		t.Fatalf("implicit enum dependencies differ:\nstock=%v\ncand =%v", wantEnums, gotEnums)
	}
	if len(gotEnums["29"]) == 0 {
		t.Fatalf("fixture did not exercise VFXType implicit values: %v", gotEnums)
	}
	if !reflect.DeepEqual(sortedStringMapValues(stockManifest.GraphID2Path), sortedStringMapValues(candManifest.GraphID2Path)) {
		t.Fatalf("GraphID2Path values differ: stock=%v cand=%v", stockManifest.GraphID2Path, candManifest.GraphID2Path)
	}

	editor, err := readEditorSnapshot(compilerPath, filepath.Join(work, "EditorGen"))
	if err != nil {
		t.Fatalf("editor snapshot: %v", err)
	}
	stockGID, err := editor.blobID("Enums.fcg")
	if err != nil {
		t.Fatal(err)
	}
	stockGraph := wire.DecodeMsg(wire.UnwrapBlob(mustReadFile(t, filepath.Join(stockDir, stockGID))), "Graph")
	var candGraph *wire.Msg
	for id, rel := range candManifest.GraphID2Path {
		if sourceKeyFromDisplay(rel) != "Enums.fcg" {
			t.Fatalf("unexpected candidate graph path %q", rel)
		}
		candGraph = wire.DecodeMsg(wire.UnwrapBlob(bundle.Files[id]), "Graph")
	}
	if stockGraph == nil || candGraph == nil {
		t.Fatal("missing enums graph")
	}

	bs, err := loadBuiltinSymbol(filepath.Join(toolchainDir, "BuiltinSymbol.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := loadCallables(toolchainDir, bs); err != nil {
		t.Fatal(err)
	}
	roles, err := bs.operandRoles(profileOperandRoles(editor.profile))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := buildProjectIndex(filepath.Join(work, "Assets"), true, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	stockIDs, err := assemblyBindings(map[string]*wire.Msg{})
	if err != nil {
		t.Fatal(err)
	}
	candIDs, err := assemblyBindings(map[string]*wire.Msg{})
	if err != nil {
		t.Fatal(err)
	}
	bindAll := func(ids bindings, graph *wire.Msg) {
		t.Helper()
		graphs := map[string]*wire.Msg{"Enums.fcg": graph}
		if err := bindEditorIDs(ids, editor); err != nil {
			t.Fatalf("editor bindings: %v", err)
		}
		if err := bindAssemblyGenerics(map[string]*wire.Msg{}, ids, bs); err != nil {
			t.Fatalf("generic bindings: %v", err)
		}
		if err := bs.bindPropertyNames(ids); err != nil {
			t.Fatalf("property bindings: %v", err)
		}
		if err := bindStockReceiverTypes(graphs, ids, editor.profile.Symbol.Seed); err != nil {
			t.Fatalf("receiver witness: %v", err)
		}
		if err := bindStockReturnTypes(graphs, idx, bs, editor, ids); err != nil {
			t.Fatalf("return-type witness: %v", err)
		}
	}
	bindAll(stockIDs, stockGraph)
	bindAll(candIDs, candGraph)

	wantCan := canonicalizer{ids: stockIDs, roles: roles, unproven: map[string]bool{}}
	gotCan := canonicalizer{ids: candIDs, roles: roles, unproven: map[string]bool{}}
	wantKey, err := wantCan.key(stockGraph, "Graph", "")
	if err != nil {
		t.Fatalf("stock graph: %v", err)
	}
	gotKey, err := gotCan.key(candGraph, "Graph", "")
	if err != nil {
		t.Fatalf("candidate graph: %v", err)
	}
	if !bytes.Equal(gotKey, wantKey) {
		t.Fatalf("enums graph differs canonically:\nstock=%s\ncand =%s", wantKey, gotKey)
	}
	if len(wantCan.unproven) != 0 || len(gotCan.unproven) != 0 {
		t.Fatalf("unproven generation operands: stock=%v candidate=%v", wantCan.unproven, gotCan.unproven)
	}
}

func canonicalElementEnums(t *testing.T, in map[string]json.RawMessage) map[string][]string {
	t.Helper()
	out := make(map[string][]string, len(in))
	for id, raw := range in {
		var items []string
		if err := json.Unmarshal(raw, &items); err != nil {
			t.Fatalf("ElementEnumValueIDs[%s]: %v", id, err)
		}
		sort.Strings(items)
		out[id] = items
	}
	return out
}

func TestRejectParityInvalidWithStock(t *testing.T) {
	compilerPath, toolchainDir := testToolchain(t)
	editorGen := realEditorGen(t)
	for _, name := range []string{"invalid", "invalid-event-conflict", "invalid-component-dup"} {
		name := name
		t.Run(name, func(t *testing.T) {
			work := assembleParityWorkspace(t, name, editorGen)
			out, stockErr := runStockCompiler(t, work, compilerPath)
			if stockErr == nil {
				t.Fatalf("stock compiler accepted invalid fixture:\n%s", out)
			}
			in := loadInputsAt(t, work, filepath.Join(work, "EditorGen"), compilerPath, toolchainDir)
			bundle, err := NewBackend().Compile(context.Background(), in, contract.CompileOptions{Workers: 1})
			if err == nil {
				t.Fatal("emitter accepted invalid fixture that stock rejected")
			}
			if bundle.Validation.Valid {
				t.Fatal("rejected compile reported a valid bundle")
			}
			var compileErr *CompileError
			if !errors.As(err, &compileErr) || len(compileErr.Diagnostics) == 0 {
				t.Fatalf("emitter rejection lacks diagnostics: %T %v", err, err)
			}
		})
	}
}

func readManifestForTest(t *testing.T, path string) scriptManifest {
	t.Helper()
	return readManifestForTestBytes(t, mustReadFile(t, path))
}

func readManifestForTestBytes(t *testing.T, data []byte) scriptManifest {
	t.Helper()
	m, err := parseScriptManifest(data)
	if err != nil {
		t.Fatalf("manifest decode: %v", err)
	}
	return m
}

func cloneOutputFiles(in map[string][]byte) map[string][]byte {
	out := make(map[string][]byte, len(in))
	for name, data := range in {
		out[name] = data
	}
	return out
}

func TestCompareOutputsDetectsTamper(t *testing.T) {
	compilerPath, toolchainDir := testToolchain(t)
	editorGen := realEditorGen(t)
	work := assembleParityWorkspace(t, "mini", editorGen)
	if out, err := runStockCompiler(t, work, compilerPath); err != nil {
		t.Fatalf("stock compiler rejected workspace: %v\n%s", err, out)
	}
	in := loadInputsAt(t, work, filepath.Join(work, "EditorGen"), compilerPath, toolchainDir)
	bundle, err := NewBackend().Compile(context.Background(), in, contract.CompileOptions{Workers: 2})
	if err != nil {
		t.Fatalf("emitter failed: %v", err)
	}
	req := ParityRequest{
		AssetsDir:    filepath.Join(work, "Assets"),
		EditorGenDir: filepath.Join(work, "EditorGen"),
		CompilerPath: compilerPath,
		ToolchainDir: toolchainDir,
		StockDir:     filepath.Join(work, "compiled"),
		EmitterFiles: bundle.Files,
	}
	report, err := CompareOutputs(req)
	if err != nil || !report.Equal() {
		t.Fatalf("baseline parity: err=%v report=%s", err, report.Summary())
	}

	// Dropping one emitter assembly must surface as missing output plus an
	// assembly difference without touching the stock tree.
	dropped := cloneOutputFiles(bundle.Files)
	var droppedName string
	for name := range dropped {
		if strings.HasSuffix(name, ".fccb") {
			droppedName = name
			delete(dropped, name)
			break
		}
	}
	if droppedName == "" {
		t.Fatal("mini fixture produced no assembly")
	}
	req.EmitterFiles = dropped
	report, err = CompareOutputs(req)
	if err != nil {
		t.Fatalf("dropped compare: %v", err)
	}
	if report.Equal() || len(report.MissingEmitter) == 0 || len(report.AssemblyDiffs) == 0 {
		t.Fatalf("dropped assembly report = %s", report.Summary())
	}

	// A structurally valid but empty manifest must fail manifest parity.
	req.EmitterFiles = cloneOutputFiles(bundle.Files)
	req.EmitterFiles[scriptManifestFileName] = []byte("{}")
	report, err = CompareOutputs(req)
	if err != nil {
		t.Fatalf("manifest compare: %v", err)
	}
	if report.Equal() || len(report.ManifestDiffs) == 0 || len(report.GraphDiffs) == 0 {
		t.Fatalf("empty manifest report = %s", report.Summary())
	}

	// Corrupt emitter blob bytes must be reported, not silently accepted.
	req.EmitterFiles = cloneOutputFiles(bundle.Files)
	for name := range req.EmitterFiles {
		if strings.HasSuffix(name, ".fccb") {
			req.EmitterFiles[name] = []byte("not-a-blob")
			break
		}
	}
	report, err = CompareOutputs(req)
	if err != nil {
		t.Fatalf("corrupt compare: %v", err)
	}
	if report.Equal() || len(report.AssemblyDiffs) == 0 {
		t.Fatalf("corrupt assembly report = %s", report.Summary())
	}
}

func TestCompareOutputsRejectsMissingStockOutput(t *testing.T) {
	if _, err := CompareOutputs(ParityRequest{StockDir: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("missing stock output directory accepted")
	}
	empty := t.TempDir()
	_, err := CompareOutputs(ParityRequest{
		StockDir:     empty,
		EmitterFiles: map[string][]byte{"ScriptManifest.json": []byte("{}")},
	})
	if err == nil || !strings.Contains(err.Error(), "ScriptManifest.json") {
		t.Fatalf("empty stock output err = %v, want missing manifest error", err)
	}
}
