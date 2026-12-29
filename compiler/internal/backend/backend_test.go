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
// same identity (Phase 9.6a plumbing pin).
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
