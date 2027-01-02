package backend_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/session"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

const libSrc = `func ListenIt(ev EventID)
func SetIt(p PropID) int
`

const mainSrc = `import "Lib.fcc" as Lib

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

func fakeInputs(files []source.File) backend.PreparedInputs {
	ed := &toolchain.EditorSnapshot{Prefix: []byte("FC"), Contract: toolchain.DefaultEditorContract()}
	gen := toolchain.NewGenerationFull("test", fakeMirror(),
		[]source.File{{Path: "Lib.fcc", Bytes: []byte(libSrc)}}, nil, "", ed)
	return backend.PreparedInputs{
		ProjectID:     "test",
		Generation:    gen,
		Files:         files,
		SourcesDigest: source.DigestFiles(files),
		SourceCount:   len(files),
	}
}

// End-to-end hermetic compile through the backend seam: verified
// bundle carries identity+proof that re-verify against the
// files, publish lands the tree on disk, and identity is stable
// across repeated compiles of the same inputs.
func TestBackendCompilePublishHermetic(t *testing.T) {
	files := []source.File{{Path: "Assets/Main.fcg", Bytes: []byte(mainSrc)}}
	b := backend.New()
	vb, err := b.Compile(fakeInputs(files), backend.CompileOptions{Mode: session.ModeFull, Manifest: true})
	if err != nil {
		t.Fatalf("Compile: %v (diags %v)", err, vb.Diagnostics)
	}
	if !vb.Validation.Valid || len(vb.Files) == 0 {
		t.Fatalf("expected valid non-empty bundle, got %+v files=%d", vb.Validation, len(vb.Files))
	}
	if vb.Identity.Key == "" || vb.Producer != backend.ProducerName {
		t.Fatalf("missing identity/producer: %+v", vb.Identity)
	}
	if err := backend.VerifyProof(vb.Proof, vb.Files); err != nil {
		t.Fatalf("VerifyProof: %v", err)
	}
	vb2, err := b.Compile(fakeInputs(files), backend.CompileOptions{Mode: session.ModeFull, Manifest: true})
	if err != nil {
		t.Fatalf("Compile #2: %v", err)
	}
	if vb2.Identity.Key != vb.Identity.Key {
		t.Fatalf("identity not stable across compiles: %s vs %s", vb2.Identity.Key, vb.Identity.Key)
	}
	out := filepath.Join(t.TempDir(), "out")
	if err := backend.Publish(out, vb); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != len(vb.Files) {
		t.Fatalf("published tree mismatch: %d entries (err %v), want %d", len(entries), err, len(vb.Files))
	}
	// Tampered bundle must refuse to publish.
	bad := vb
	bad.Files = map[string][]byte{}
	for k, v := range vb.Files {
		bad.Files[k] = v
	}
	for k := range bad.Files {
		bad.Files[k] = []byte("tampered")
		break
	}
	if err := backend.Publish(filepath.Join(t.TempDir(), "out2"), bad); err == nil {
		t.Fatal("Publish accepted tampered bundle")
	}
}

// Worker count is configuration, never semantics: compiles at
// 1 and 8 workers must produce byte-identical bundles and the
// same identity.
func TestBackendWorkersInvariant(t *testing.T) {
	files := []source.File{{Path: "Assets/Main.fcg", Bytes: []byte(mainSrc)}}
	b := backend.New()
	one, err := b.Compile(fakeInputs(files), backend.CompileOptions{Mode: session.ModeFull, Manifest: true, Workers: 1})
	if err != nil {
		t.Fatalf("workers=1: %v", err)
	}
	eight, err := b.Compile(fakeInputs(files), backend.CompileOptions{Mode: session.ModeFull, Manifest: true, Workers: 8})
	if err != nil {
		t.Fatalf("workers=8: %v", err)
	}
	if one.Identity.Key != eight.Identity.Key {
		t.Fatalf("identity differs by workers: %s vs %s", one.Identity.Key, eight.Identity.Key)
	}
	if len(one.Files) != len(eight.Files) {
		t.Fatalf("file counts differ: %d vs %d", len(one.Files), len(eight.Files))
	}
	for name, data := range one.Files {
		if string(eight.Files[name]) != string(data) {
			t.Fatalf("file %s differs between workers=1 and workers=8", name)
		}
	}
}

// Diagnostic failure surfaces as ErrCompileFailed with the
// diagnostics on the bundle and no files.
func TestBackendCompileFailure(t *testing.T) {
	files := []source.File{{Path: "Assets/Bad.fcg", Bytes: []byte("static graph Bad { func Broken( }")}}
	vb, err := backend.New().Compile(fakeInputs(files), backend.CompileOptions{Manifest: true})
	if !errors.Is(err, backend.ErrCompileFailed) {
		t.Fatalf("err = %v, want ErrCompileFailed", err)
	}
	if vb.Validation.Valid || len(vb.Diagnostics) == 0 || len(vb.Files) != 0 {
		t.Fatalf("failure bundle shape wrong: valid=%v diags=%d files=%d", vb.Validation.Valid, len(vb.Diagnostics), len(vb.Files))
	}
}

// LoadInputs builds generation + sorted relative sources from
// real directories (fixture mirror), once, with stable digests.
func TestLoadInputsHermetic(t *testing.T) {
	mirrorBytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "core", "toolchain-generation", "mirror.json"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	release := filepath.Join(root, "release")
	proj := filepath.Join(root, "Proj")
	for _, d := range []string{release, filepath.Join(proj, "Assets", "Sub")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(release, "BuiltinSymbol.json"), mirrorBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "Assets", "Main.fcg"), []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "Assets", "Sub", "Note.txt"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}
	in, err := backend.LoadInputs(backend.LoadOptions{AssetsDir: filepath.Join(proj, "Assets"), ReleaseDir: release})
	if err != nil {
		t.Fatalf("LoadInputs: %v", err)
	}
	if in.Generation == nil || in.ProjectID != "Proj" {
		t.Fatalf("unexpected inputs: %+v", in)
	}
	if len(in.Files) != 1 || in.Files[0].Path != "Assets/Main.fcg" {
		t.Fatalf("files = %+v, want just Assets/Main.fcg", in.Files)
	}
	if in.SourcesDigest != source.DigestFiles(in.Files) || in.SourceCount != 1 {
		t.Fatalf("digest/count mismatch: %s %d", in.SourcesDigest, in.SourceCount)
	}
	in2, err := backend.LoadInputs(backend.LoadOptions{AssetsDir: filepath.Join(proj, "Assets"), ReleaseDir: release})
	if err != nil {
		t.Fatal(err)
	}
	if in2.SourcesDigest != in.SourcesDigest || in2.Generation.SemanticDigest != in.Generation.SemanticDigest {
		t.Fatal("LoadInputs not deterministic across loads")
	}
	if !strings.HasPrefix(in.Root, root) {
		t.Fatalf("Root = %q, want under %q", in.Root, root)
	}
}

// writeEditorGenSettings writes the minimal real-project
// settings shape (ECA assets + main.gproj) that marks a
// project as generatable headlessly.
func writeEditorGenSettings(t *testing.T, proj string) {
	t.Helper()
	ps := filepath.Join(proj, "ProjectSettings")
	if err := os.MkdirAll(ps, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(ps, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ECATypeSetting.asset", `{"TypeDefines": {"Custom1": {"label": "My Comp", "name": "Custom1", "bases": ["Component"], "typeID": 100050, "PropDefines": [{"propID": 100051, "name": "PROP_1", "label": "Hp", "type": "Int"}]}}}`)
	write("ECAEnumSetting.asset", `{"enumDefines": {}}`)
	write("ECAEventSetting.asset", `{"customEventDefines": {}}`)
	write("ECATupleSetting.asset", `{"tupleDefines": {}}`)
	write("ECAAliasSetting.asset", `{"aliasDefines": {}}`)
	if err := os.WriteFile(filepath.Join(proj, "main.gproj"), []byte(`{"nsId":"AbCdEfGh"}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestLoadInputsGeneratesEditorGenWhenMissing: a real-shaped
// project without a Studio snapshot gets a generated editor
// tier in memory (embedded stock description); the on-disk
// snapshot, when present, still wins. NoEditorGen opts out.
func TestLoadInputsGeneratesEditorGenWhenMissing(t *testing.T) {
	root := t.TempDir()
	release, proj := writeReleaseFixture(t, root)
	writeEditorGenSettings(t, proj)
	opts := backend.LoadOptions{AssetsDir: filepath.Join(proj, "Assets"), ReleaseDir: release}
	in, err := backend.LoadInputs(opts)
	if err != nil {
		t.Fatalf("LoadInputs: %v", err)
	}
	if in.Generation == nil || in.Generation.Editor == nil {
		t.Fatalf("generated editor tier missing: %+v", in.Generation)
	}
	foundLib := false
	for _, f := range in.Generation.EditorLibs {
		if strings.HasSuffix(f.Path, "EditorGenLib.fcc") {
			foundLib = true
		}
	}
	if !foundLib {
		t.Fatalf("EditorGenLib.fcc not in editor libs: %v", in.Generation.EditorLibs)
	}
	// Semantic identity is stable across generations even
	// though the Res graph ID is re-minted per call.
	in2, err := backend.LoadInputs(opts)
	if err != nil {
		t.Fatal(err)
	}
	if in2.Generation.SemanticDigest != in.Generation.SemanticDigest {
		t.Fatal("regenerated editorGen not semantically deterministic")
	}
	// Opt-out keeps the nil tier.
	off := opts
	off.NoEditorGen = true
	in3, err := backend.LoadInputs(off)
	if err != nil {
		t.Fatal(err)
	}
	if in3.Generation.Editor != nil {
		t.Fatal("NoEditorGen still produced an editor tier")
	}
}

// TestLoadInputsInvalidSymbolFileShape: a corrupted
// on-disk EditorGenSymbol.json fails load with stock's
// Error_InvalidSymbolFile shape (REA probe 2027-01-02).
func TestLoadInputsInvalidSymbolFileShape(t *testing.T) {
	root := t.TempDir()
	release, proj := writeReleaseFixture(t, root)
	egDir := filepath.Join(proj, "Temp", "UGCLanguage", "editorGen")
	if err := os.MkdirAll(egDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(egDir, "EditorGenSymbol.json"), []byte("{truncated"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := backend.LoadInputs(backend.LoadOptions{AssetsDir: filepath.Join(proj, "Assets"), ReleaseDir: release})
	if err == nil {
		t.Fatal("corrupt symbol file accepted")
	}
	want := "[Error_InvalidSymbolFile] The symbol file parsing failed: "
	if !strings.HasPrefix(err.Error(), want) || !strings.Contains(err.Error(), "EditorGenSymbol.json") || !strings.HasSuffix(err.Error(), "map[]") {
		t.Fatalf("error = %q, want stock InvalidSymbolFile shape", err.Error())
	}
}

// TestLoadInputsDuplicateSymbolShape: duplicated symbol
// entries fail load with stock's
// Error_SymbolIdentifierDuplicate shape naming both sites.
func TestLoadInputsDuplicateSymbolShape(t *testing.T) {
	root := t.TempDir()
	release, proj := writeReleaseFixture(t, root)
	egDir := filepath.Join(proj, "Temp", "UGCLanguage", "editorGen")
	if err := os.MkdirAll(egDir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := `{"NameSpace":{"Name":"AAAA","ID":0,"UIDSeed":100001},"FileSpaces":[{"Path":"EditorGenLib.fcc","Symbol":{"Components":[{"Name":"Comp","ID":100050,"Props":[]},{"Name":"Comp","ID":100050,"Props":[]}],"Events":[],"Graphs":[],"Enums":[],"Tuples":[]}}]}`
	if err := os.WriteFile(filepath.Join(egDir, "EditorGenSymbol.json"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := backend.LoadInputs(backend.LoadOptions{AssetsDir: filepath.Join(proj, "Assets"), ReleaseDir: release})
	if err == nil {
		t.Fatal("duplicate symbol entries accepted")
	}
	msg := err.Error()
	for _, want := range []string{
		"[Error_SymbolIdentifierDuplicate] Duplicate symbol: Comp",
		"component Comp (ID=100050)",
		"[Components[1]]", "[Components[0]]",
		"FCC declaration unavailable",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q missing %q", msg, want)
		}
	}
}

// releaseFixtureEnv points every standard install root at empty
// temp dirs so resolution can only succeed via an explicit hint
// (a Program Files machine layout, where the per-user default
// path does not exist).
func releaseFixtureEnv(t *testing.T, root string) {
	t.Helper()
	for _, env := range []string{"LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)"} {
		d := filepath.Join(root, "empty-"+env)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv(env, d)
	}
	t.Setenv("CRAFTLAND_STOCK_RELEASE", "")
	t.Setenv("CRAFTLAND_STUDIO_DIR", "")
}

func writeReleaseFixture(t *testing.T, root string) (release, proj string) {
	t.Helper()
	mirrorBytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "core", "toolchain-generation", "mirror.json"))
	if err != nil {
		t.Fatal(err)
	}
	release = filepath.Join(root, "hint-release")
	proj = filepath.Join(root, "Proj")
	for _, d := range []string{release, filepath.Join(proj, "Assets")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(release, "BuiltinSymbol.json"), mirrorBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "Assets", "Main.fcg"), []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	return release, proj
}

// TestLoadInputsReleaseHint: a slot binary lives inside the
// release dir itself, so the wrapper passes its own exe dir as a
// hint and load succeeds even when no standard install root
// exists on this machine (Program Files installs).
func TestLoadInputsReleaseHint(t *testing.T) {
	root := t.TempDir()
	release, proj := writeReleaseFixture(t, root)
	releaseFixtureEnv(t, root)
	in, err := backend.LoadInputs(backend.LoadOptions{
		AssetsDir:    filepath.Join(proj, "Assets"),
		ReleaseHints: []string{filepath.Join(root, "nope"), release},
	})
	if err != nil {
		t.Fatalf("LoadInputs via hint: %v", err)
	}
	if in.Generation == nil {
		t.Fatal("hint load produced no generation")
	}
}

// TestLoadInputsReleaseNotFoundListsTried: when no candidate
// exists the error names every tried path (hint and standard
// roots), not one guessed default.
func TestLoadInputsReleaseNotFoundListsTried(t *testing.T) {
	root := t.TempDir()
	_, proj := writeReleaseFixture(t, root)
	releaseFixtureEnv(t, root)
	hint := filepath.Join(root, "hint-missing")
	_, err := backend.LoadInputs(backend.LoadOptions{
		AssetsDir:    filepath.Join(proj, "Assets"),
		ReleaseHints: []string{hint},
	})
	if err == nil {
		t.Fatal("LoadInputs succeeded with no release dir anywhere")
	}
	for _, want := range []string{hint, filepath.Join(root, "empty-ProgramFiles")} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not list tried candidate %q", err, want)
		}
	}
}
