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
	"strconv"
	"strings"
	"testing"
	"time"

	"craftland/compiler/contract"
	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/snapshot"
)

func runStockCompiler(t *testing.T, work, compilerPath string) ([]byte, error) {
	t.Helper()
	return runStockCompilerMode(work, compilerPath, "compiled", false)
}

func runStockCompilerMode(work, compilerPath, output string, debug bool) ([]byte, error) {
	args := []string{
		"-i", "Assets", "-o", output,
		"-e", "EditorGen", "-s", filepath.Join("EditorGen", "EditorGenSymbol.json"),
		"-g", "-bnd", "-----------boundary-----------",
	}
	if debug {
		args = append(args, "-d")
	}
	cmd := exec.Command(compilerPath, args...)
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

func TestCarrierIdentityWithStock(t *testing.T) {
	compilerPath, toolchainDir := testToolchain(t)
	root := fixtureRoot(t, "carrier-identity")
	editorGen := filepath.Join(root, "EditorGen")
	t.Run("accept", func(t *testing.T) {
		work := assembleParityWorkspaceRoot(t, filepath.Join(root, "accept"), editorGen)
		assertParityWithStock(t, work, compilerPath, toolchainDir)
	})
	for _, test := range []struct {
		name          string
		line          int
		stockCode     string
		candidateCode string
	}{
		{"DifferentResource", 7, "Error_GenericMissmatch", "local-value"},
		{"Sibling", 6, "Error_GenericMissmatch", "local-value"},
		{"ScalarWidth", 7, "Error_GenericMissmatch", "local-value"},
		{"DifferentEnum", 7, "Error_GenericMissmatch", "local-value"},
		{"AliasSibling", 8, "Error_AssignmentTypeNotMatch", "unbound-call-statement"},
		{"LocalCarrier", 7, "Error_AssignmentTypeNotMatch", "local-value"},
		{"LocalCollection", 6, "Error_AssignmentTypeNotMatch", "local-value"},
		{"CastWidth", 7, "Error_AsTypeToDiffEnum", "return-value"},
		{"OrderNonNumeric", 6, "Error_NonNumericForComparison", "return-value"},
		{"LogicalNonBool", 6, "Error_NonBoolForLogic", "return-value"},
		{"LogicalBoolCarrier", 6, "Error_NonBoolForLogic", "return-value"},
		{"CallbackSibling", 10, "Error_AssignmentTypeNotMatch", "local-value"},
		{"ReturnMissing", 6, "Error_MustReturnValue", "return-value"},
		{"ReturnUndeclared", 7, "Error_NoReturnTypeDeclared", "return-value"},
		{"ArithmeticNominal", 6, "Error_NonNumericForArithmetic", "return-value"},
		{"NonNullAlias", 6, "Error_AssignmentTypeNotMatch", "local-value"},
		{"ScalarNil", 6, "Error_AssignmentTypeNotMatch", "local-value"},
	} {
		t.Run("reject/"+test.name, func(t *testing.T) {
			work := t.TempDir()
			assets := filepath.Join(work, "Assets")
			editor := filepath.Join(work, "EditorGen")
			if err := copyDir(editorGen, editor); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(assets, 0o755); err != nil {
				t.Fatal(err)
			}
			file := test.name + ".fcg"
			for _, source := range []string{file, "Types.fcc"} {
				raw := mustReadFile(t, filepath.Join(root, "reject", "Assets", source))
				if err := os.WriteFile(filepath.Join(assets, source), raw, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			out, stockErr := runStockCompiler(t, work, compilerPath)
			site := file + ":" + strconv.Itoa(test.line) + ":"
			if stockErr == nil || !bytes.Contains(out, []byte(test.stockCode)) || !bytes.Contains(out, []byte(site)) {
				t.Fatalf("expected %s at %s: %v\n%s", test.stockCode, site, stockErr, out)
			}
			in := loadInputsAt(t, work, editor, compilerPath, toolchainDir)
			bundle, err := NewBackend().Compile(context.Background(), in, contract.CompileOptions{Workers: 1})
			if err != nil && !bundle.Validation.Valid {
				for _, diagnostic := range bundle.Diagnostics {
					if diagnostic.File == file && diagnostic.Line == test.line && diagnostic.Code == test.candidateCode {
						return
					}
				}
			}
			t.Fatalf("expected %s at %s: %v, %+v", test.candidateCode, site, err, bundle.Diagnostics)
		})
	}
}

func assertParityWithStock(t *testing.T, work, compilerPath, toolchainDir string) {
	t.Helper()
	if out, err := runStockCompiler(t, work, compilerPath); err != nil {
		t.Fatalf("stock compiler rejected workspace: %v\n%s", err, out)
	}
	in := loadInputsAt(t, work, filepath.Join(work, "EditorGen"), compilerPath, toolchainDir)
	bundle, source, err := NewBackend().CompileForParity(context.Background(), in, contract.CompileOptions{Workers: 4})
	if err != nil {
		t.Fatalf("emitter failed: %v (%+v)", err, bundle.Diagnostics)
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
		Inputs:       &in,
		SourceIndex:  source,
	})
	if err != nil {
		t.Fatalf("canonical parity compare: %v", err)
	}
	if !report.Equal() {
		t.Fatalf("canonical parity diff: %s", report.Summary())
	}
	t.Logf("canonical parity %s", report.Summary())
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

func TestParityProjectModeMatrix(t *testing.T) {
	project := os.Getenv("FC_TEST_PROJECT")
	if project == "" {
		t.Skip("set FC_TEST_PROJECT to run the OB56 mode matrix")
	}
	compilerPath, toolchainDir := testToolchain(t)
	editorGen := os.Getenv("FC_TEST_EDITORGEN")
	if editorGen == "" {
		editorGen = filepath.Join(project, "Temp", "UGCLanguage", "editorGen")
	}
	work := stageProjectSources(t, filepath.Join(project, "Assets"), editorGen)
	assets := filepath.Join(work, "Assets")
	editorGen = filepath.Join(work, "EditorGen")
	// OB56 exposes -d. Optimize currently changes only the candidate's identity.
	cacheDir := t.TempDir()
	for _, debug := range []bool{false, true} {
		t.Run("debug-"+strconv.FormatBool(debug), func(t *testing.T) {
			start := time.Now()
			stockDir := "compiled-" + strconv.FormatBool(debug)
			out, stockErr := runStockCompilerMode(work, compilerPath, stockDir, debug)
			t.Logf("stock elapsed=%s error=%v", time.Since(start).Round(time.Millisecond), stockErr)
			var baseline contract.VerifiedBundle
			for _, optimize := range []bool{false, true} {
				t.Run("optimize-"+strconv.FormatBool(optimize), func(t *testing.T) {
					in, err := snapshot.Load(snapshot.LoadOptions{
						ProjectID: filepath.Base(project), Kind: contract.InvocationPreview,
						Root: work, AssetsDir: assets, EditorGenDir: editorGen,
						CompilerPath: compilerPath, ToolchainDir: toolchainDir, Debug: debug, Optimize: optimize,
					})
					if err != nil {
						t.Fatal(err)
					}
					b := NewBackend()
					b.graphCache = openL2GraphCache(openParseCache(cacheDir))
					start := time.Now()
					got, compileErr := b.Compile(context.Background(), in, contract.CompileOptions{Workers: 4, ParseCacheDir: cacheDir})
					t.Logf("candidate elapsed=%s error=%v L2=%+v", time.Since(start).Round(time.Millisecond), compileErr, b.graphCache.stats())
					if stockErr != nil || compileErr != nil || !got.Validation.Valid {
						t.Fatalf("expected both compilers to accept; stock=%v %s; candidate=%v %+v %+v", stockErr, out, compileErr, got.Diagnostics, got.Validation)
					}
					if got.Identity.Debug != debug || got.Identity.Optimize != optimize || b.graphCache.stats().Hits != 0 {
						t.Fatalf("mode isolation failed: identity=%+v L2=%+v", got.Identity, b.graphCache.stats())
					}
					report, err := CompareOutputs(ParityRequest{
						AssetsDir: assets, EditorGenDir: editorGen, CompilerPath: compilerPath,
						ToolchainDir: toolchainDir, StockDir: filepath.Join(work, stockDir), EmitterFiles: got.Files, Debug: debug,
					})
					if err != nil || !report.Equal() {
						t.Fatalf("canonical parity: %v %s", err, report.Summary())
					}
					if !optimize {
						baseline = got
					} else if baseline.Identity != (contract.BundleIdentity{}) &&
						(baseline.Identity.Key == got.Identity.Key || !reflect.DeepEqual(baseline.Files, got.Files)) {
						t.Fatal("Optimize should partition the cache while producing identical files")
					}
					t.Logf("canonical parity pass (%d candidate files)", len(got.Files))
				})
			}
		})
	}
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
	candManifest := readManifestForTestBytes(t, bundle.Files[emit.ScriptManifestFileName])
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
	stockGID, err := editor.BlobID("Enums.fcg")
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

	bs, err := emit.LoadBuiltinSymbol(filepath.Join(toolchainDir, "BuiltinSymbol.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := loader.LoadCallables(toolchainDir, bs); err != nil {
		t.Fatal(err)
	}
	roles, err := builtinOperandRoles(bs, editor.Profile.Roles())
	if err != nil {
		t.Fatal(err)
	}
	idx, err := buildProjectIndex(filepath.Join(work, "Assets"), true, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	stockIDs, err := bind.AssemblyBindings(map[string]*wire.Msg{})
	if err != nil {
		t.Fatal(err)
	}
	candIDs, err := bind.AssemblyBindings(map[string]*wire.Msg{})
	if err != nil {
		t.Fatal(err)
	}
	bindAll := func(ids bindings, graph *wire.Msg) {
		t.Helper()
		graphs := map[string]*wire.Msg{"Enums.fcg": graph}
		if err := bind.BindEditorIDs(ids, editor); err != nil {
			t.Fatalf("editor bindings: %v", err)
		}
		if err := emit.BindAssemblyGenerics(map[string]*wire.Msg{}, ids, bs); err != nil {
			t.Fatalf("generic bindings: %v", err)
		}
		if err := bind.BindBuiltinPropertyNames(bs, ids); err != nil {
			t.Fatalf("property bindings: %v", err)
		}
		if err := bind.BindStockReceiverTypes(graphs, ids, editor.Profile.Symbol.Seed); err != nil {
			t.Fatalf("receiver witness: %v", err)
		}
		if err := bind.BindStockReturnTypes(graphs, bindIndexOf(idx), bs, editor, ids); err != nil {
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
	diagnosticCode := map[string]string{
		"invalid-declaration-nominal":  "Error_IdentifierUndefined",
		"invalid-declaration-readonly": "Error_Readonly",
		"invalid-declaration-platform": "Error_CallNonServerMetaWithServer",
	}
	for _, name := range []string{
		"invalid", "invalid-event-conflict", "invalid-component-dup", "invalid-enum-assembly",
		"invalid-declaration-nominal", "invalid-declaration-readonly", "invalid-declaration-platform", "invalid-type-projection",
	} {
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
			if code := diagnosticCode[name]; code != "" {
				if !bytes.Contains(out, []byte(code)) {
					t.Fatalf("stock rejection lacks %s:\n%s", code, out)
				}
				for _, diagnostic := range compileErr.Diagnostics {
					if diagnostic.Code == code || strings.Contains(diagnostic.Message, code) {
						return
					}
				}
				t.Fatalf("emitter rejection lacks %s: %+v", code, compileErr.Diagnostics)
			}
		})
	}
}

func readManifestForTest(t *testing.T, path string) emit.ScriptManifest {
	t.Helper()
	return readManifestForTestBytes(t, mustReadFile(t, path))
}

func readManifestForTestBytes(t *testing.T, data []byte) emit.ScriptManifest {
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
	opts := contract.CompileOptions{Workers: 2, ParseCacheDir: t.TempDir()}
	bundle, source, err := NewBackend().CompileForParity(context.Background(), in, opts)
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
	req.Inputs = &in
	req.SourceOptions = opts
	if cached, err := CompareOutputs(req); err != nil || !reflect.DeepEqual(cached, report) {
		t.Fatalf("parity through the parse cache: err=%v report=%s", err, cached.Summary())
	}
	req.SourceIndex = source
	if reused, err := CompareOutputs(req); err != nil || !reflect.DeepEqual(reused, report) {
		t.Fatalf("parity through the reused index: err=%v report=%s", err, reused.Summary())
	}
	t.Run("reject another generation", func(t *testing.T) {
		changed := req
		other := in
		other.Optimize = !other.Optimize
		changed.Inputs = &other
		if _, err := CompareOutputs(changed); err == nil || !strings.Contains(err.Error(), "another snapshot") {
			t.Fatalf("expected a snapshot mismatch, got %v", err)
		}
	})
	t.Run("cache lookup checks actual source digest", func(t *testing.T) {
		changed := req
		changed.SourceIndex = nil
		file := filepath.Join(in.AssetsDir, "Main.fcg")
		sourceBytes := mustReadFile(t, file)
		edited := bytes.Replace(sourceBytes, []byte("graph"), []byte("Graph"), 1)
		if bytes.Equal(edited, sourceBytes) {
			t.Fatal("fixture needs a same-size edit")
		}
		if err := os.WriteFile(file, edited, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.WriteFile(file, sourceBytes, 0o644); err != nil {
				t.Fatal(err)
			}
		})
		if _, err := CompareOutputs(changed); err == nil || !strings.Contains(err.Error(), "source changed while indexing: Main.fcg") {
			t.Fatalf("expected a source digest mismatch, got %v", err)
		}
	})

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
	req.EmitterFiles[emit.ScriptManifestFileName] = []byte("{}")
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

func TestParityDetectsWrongDeclaredPropertyOwner(t *testing.T) {
	compilerPath, toolchainDir := testToolchain(t)
	fixture := filepath.Join("..", "..", "testdata", "corpus", "declarationregistry")
	work := assembleParityWorkspaceRoot(t, fixture, realEditorGen(t))
	if out, err := runStockCompiler(t, work, compilerPath); err != nil {
		t.Fatalf("stock rejected registry fixture: %v\n%s", err, out)
	}
	editorGen := filepath.Join(work, "EditorGen")
	in := loadInputsAt(t, work, editorGen, compilerPath, toolchainDir)
	bundle, source, err := NewBackend().CompileForParity(context.Background(), in, contract.CompileOptions{Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	req := ParityRequest{AssetsDir: filepath.Join(work, "Assets"), EditorGenDir: editorGen,
		CompilerPath: compilerPath, ToolchainDir: toolchainDir, StockDir: filepath.Join(work, "compiled"),
		EmitterFiles: bundle.Files, Inputs: &in, SourceIndex: source}
	if report, err := CompareOutputs(req); err != nil || !report.Equal() {
		t.Fatalf("baseline: %v %s", err, report.Summary())
	}
	manifest := readManifestForTestBytes(t, bundle.Files[emit.ScriptManifestFileName])
	var graphID string
	for id, file := range manifest.GraphID2Path {
		if sourceKeyFromDisplay(file) == "Probe.fcg" {
			graphID = id
			break
		}
	}
	graph, err := decodeGraph(bundle.Files[graphID])
	if err != nil {
		t.Fatal(err)
	}
	var written uint64
	var read *wire.Msg
	err = bind.WalkCallers(graph, "Graph", func(call *wire.Msg) error {
		args := wire.MsgList(call, wire.FuncCallerFieldParams)
		if len(args) < 2 {
			return nil
		}
		switch wire.MsgStr(call, wire.FuncCallerFieldName) {
		case "Invoke SetReplicationData":
			if len(args) == 4 && wire.MsgFirst(args[0], wire.VarValueFieldFuncValue) != nil && written == 0 {
				written, _ = wire.MsgVar(args[1], wire.VarValueFieldInt64Value)
			}
		case "Invoke GetReplicationData":
			if read == nil {
				read = args[1]
			}
		}
		return nil
	})
	childProp, _ := wire.MsgVar(read, wire.VarValueFieldInt64Value)
	row := manifest.ScriptDepend[graphID]
	var baseOwner, childOwner string
	for owner, props := range row.PartialPropItems {
		for _, prop := range props {
			switch prop {
			case written:
				baseOwner = owner
			case childProp:
				childOwner = owner
			}
		}
	}
	if err != nil || written == 0 || childProp == 0 || baseOwner == "" || childOwner == "" || baseOwner == childOwner {
		t.Fatalf("probe needs two distinct registered property owners: %v %+v", err, row.PartialPropItems)
	}
	if _, err := strconv.ParseUint(baseOwner, 10, 64); err != nil {
		t.Fatal(err)
	}
	t.Run("graph operand", func(t *testing.T) {
		read.V[wire.VarValueFieldInt64Value] = v64(written)
		req.EmitterFiles = cloneOutputFiles(bundle.Files)
		req.EmitterFiles[graphID] = wire.WrapBlob(wire.EncodeMsg(graph, "Graph"))
		report, err := CompareOutputs(req)
		if err != nil || len(report.GraphDiffs) == 0 {
			t.Fatalf("wrong valid property accepted: %v %s", err, report.Summary())
		}
	})
	t.Run("manifest owner", func(t *testing.T) {
		delete(row.PartialPropItems, childOwner)
		row.PartialPropItems[baseOwner] = append(row.PartialPropItems[baseOwner], childProp)
		manifest.ScriptDepend[graphID] = row
		req.EmitterFiles = cloneOutputFiles(bundle.Files)
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		req.EmitterFiles[emit.ScriptManifestFileName] = data
		report, err := CompareOutputs(req)
		if err != nil || len(report.ManifestDiffs) == 0 {
			t.Fatalf("wrong valid owner accepted: %v %s", err, report.Summary())
		}
	})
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
