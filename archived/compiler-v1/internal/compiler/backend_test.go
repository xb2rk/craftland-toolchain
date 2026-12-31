package compiler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
)

func TestCompileMiniEndToEnd(t *testing.T) {
	in := loadTestInputs(t, "mini", syntheticEditorGen(t))
	backend := NewBackend()
	bundle, err := backend.Compile(context.Background(), in, contract.CompileOptions{Workers: 1})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if !bundle.Validation.Valid {
		t.Fatalf("validator rejected bundle: %+v", bundle.Validation)
	}
	if len(bundle.Files) != 6 {
		t.Fatalf("output files = %d, want 6 (2 assemblies, 3 graphs, manifest)", len(bundle.Files))
	}
	if bundle.Identity != bundle.Proof.Identity {
		t.Fatal("proof identity differs from bundle identity")
	}
	if err := contract.VerifyProof(bundle.Proof, bundle.Files); err != nil {
		t.Fatalf("proof verification: %v", err)
	}
	if bundle.Identity.SourceCount != 5 || bundle.Identity.EditorGenFileCount != 2 {
		t.Fatalf("identity counts = %+v", bundle.Identity)
	}
	if bundle.Identity.Seed != 100017 || bundle.Identity.EffectiveSeed != 100017 {
		t.Fatalf("seed fields = %d/%d", bundle.Identity.Seed, bundle.Identity.EffectiveSeed)
	}
	var manifest struct {
		GraphID2Path map[string]string
		ScriptDepend map[string]json.RawMessage
	}
	if err := json.Unmarshal(bundle.Files[emit.ScriptManifestFileName], &manifest); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	wantPaths := map[string]bool{
		"./Assets/Lib.fcg": true, "./Assets/Main.fcg": true, "./Assets/Uses.fcg": true,
	}
	if len(manifest.GraphID2Path) != len(wantPaths) {
		t.Fatalf("GraphID2Path = %v", manifest.GraphID2Path)
	}
	for id, path := range manifest.GraphID2Path {
		if !wantPaths[path] {
			t.Fatalf("unexpected graph path %q", path)
		}
		if _, ok := bundle.Files[id]; !ok {
			t.Fatalf("missing graph blob file for %s", path)
		}
	}
	if len(manifest.ScriptDepend) != 2 {
		t.Fatalf("ScriptDepend rows = %d, want 2", len(manifest.ScriptDepend))
	}
}

func TestCompileDeterministicAcrossWorkers(t *testing.T) {
	editorGen := syntheticEditorGen(t)
	in := loadTestInputs(t, "mini", editorGen)
	backend := NewBackend()
	var base contract.VerifiedBundle
	for i, workers := range []int{1, 2, 4, 1} {
		bundle, err := backend.Compile(context.Background(), in, contract.CompileOptions{Workers: workers})
		if err != nil {
			t.Fatalf("workers=%d: %v", workers, err)
		}
		if !bundle.Validation.Valid {
			t.Fatalf("workers=%d: invalid bundle: %+v", workers, bundle.Validation)
		}
		if i == 0 {
			base = bundle
			continue
		}
		if bundle.Identity != base.Identity {
			t.Fatalf("workers=%d: identity changed:\n%+v\n%+v", workers, bundle.Identity, base.Identity)
		}
		if !reflect.DeepEqual(bundle.Proof, base.Proof) {
			t.Fatalf("workers=%d: proof changed", workers)
		}
		if len(bundle.Files) != len(base.Files) {
			t.Fatalf("workers=%d: file count %d vs %d", workers, len(bundle.Files), len(base.Files))
		}
		for name, want := range base.Files {
			got, ok := bundle.Files[name]
			if !ok {
				t.Fatalf("workers=%d: missing %s", workers, name)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("workers=%d: file %s differs", workers, name)
			}
		}
	}
}

func TestCompileImplicitEnumsFixture(t *testing.T) {
	in := loadTestInputs(t, "enums", syntheticEditorGen(t))
	bundle, err := NewBackend().Compile(context.Background(), in, contract.CompileOptions{Workers: 2})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if !bundle.Validation.Valid {
		t.Fatalf("validator rejected bundle: %+v", bundle.Validation)
	}
	var manifest emit.ScriptManifest
	if err := json.Unmarshal(bundle.Files[emit.ScriptManifestFileName], &manifest); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	raw, ok := manifest.ElementEnumValueIDs["29"]
	if !ok {
		t.Fatalf("missing implicit enum dependencies: %+v", manifest.ElementEnumValueIDs)
	}
	var got []string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("enum values: %v", err)
	}
	want := []string{"UGC_T_37_WZY_WS_VFX4", "WS_VFX_THUNDER"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("implicit enum values = %v, want %v", got, want)
	}
}

func TestMissingImplicitEnumFailsClosed(t *testing.T) {
	work := t.TempDir()
	assets := filepath.Join(work, "Assets")
	if err := os.MkdirAll(assets, 0o755); err != nil {
		t.Fatal(err)
	}
	source := `import "StdLibrary.fcc" as StdLibrary

static graph MissingEnum {
  func Resolve() string {
    return VFXType.Sphere as string
  }
}
`
	if err := os.WriteFile(filepath.Join(assets, "MissingEnum.fcg"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	compilerPath, toolchainDir := testToolchain(t)
	in := loadInputsAt(t, work, syntheticEditorGen(t), compilerPath, toolchainDir)
	all, err := dialect.All()
	if err != nil {
		t.Fatal(err)
	}
	d := all[0]
	delete(d.ImplicitEnumValues, "VFXType.Sphere")
	registry, err := dialect.NewRegistry([]dialect.Descriptor{d})
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewBackendWithRegistry(registry).Compile(context.Background(), in, contract.CompileOptions{Workers: 1})
	if err == nil || !strings.Contains(err.Error(), "missing reviewed implicit enum values in dialect ob56-1.14.0: VFXType.Sphere") {
		t.Fatalf("error = %v, want fail-closed missing implicit enum", err)
	}
}

func TestCompileRejectsInvalidFixture(t *testing.T) {
	in := loadTestInputs(t, "invalid", syntheticEditorGen(t))
	backend := NewBackend()
	bundle, err := backend.Compile(context.Background(), in, contract.CompileOptions{Workers: 1})
	if err == nil {
		t.Fatal("invalid fixture compiled successfully")
	}
	var compileErr *CompileError
	if !errors.As(err, &compileErr) {
		t.Fatalf("error type = %T (%v), want *CompileError", err, err)
	}
	if len(bundle.Diagnostics) == 0 {
		t.Fatal("missing diagnostics for invalid fixture")
	}
	if bundle.Validation.Valid {
		t.Fatal("invalid bundle marked valid")
	}
	// Invalid inputs must fail before producing output files.
	if len(bundle.Files) != 0 {
		t.Fatalf("failed compile returned %d files", len(bundle.Files))
	}
}

// TestGoldenMiniSynthetic pins the byte digests, identity and proof of the
// synthetic-EditorGen mini build. The golden is generated from the pinned
// OB56 toolchain; it intentionally contains no machine paths or timestamps.
func TestGoldenMiniSynthetic(t *testing.T) {
	in := loadTestInputs(t, "mini", syntheticEditorGen(t))
	bundle, err := NewBackend().Compile(context.Background(), in, contract.CompileOptions{Workers: 2})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", "mini-synthetic.json"))
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Identity contract.BundleIdentity `json:"identity"`
		Proof    contract.Proof          `json:"proof"`
	}
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatalf("golden: %v", err)
	}
	if bundle.Identity != golden.Identity {
		t.Fatalf("identity drift:\ngot =%+v\nwant=%+v", bundle.Identity, golden.Identity)
	}
	if !reflect.DeepEqual(bundle.Proof, golden.Proof) {
		t.Fatalf("proof drift:\ngot =%+v\nwant=%+v", bundle.Proof, golden.Proof)
	}
}

func TestCompileDetectsSnapshotDrift(t *testing.T) {
	work := t.TempDir()
	if err := copyDir(filepath.Join(fixtureRoot(t, "mini"), "Assets"), filepath.Join(work, "Assets")); err != nil {
		t.Fatal(err)
	}
	editorGen := syntheticEditorGen(t)
	compilerPath, toolchainDir := testToolchain(t)
	in := loadInputsAt(t, work, editorGen, compilerPath, toolchainDir)
	if err := os.WriteFile(filepath.Join(work, "Assets", "Lib.fcg"),
		[]byte("static graph Lib {\n  Count int = 1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := NewBackend().Compile(context.Background(), in, contract.CompileOptions{Workers: 1})
	if err == nil || !strings.Contains(err.Error(), "snapshot") {
		t.Fatalf("stale snapshot error = %v, want snapshot drift", err)
	}
}

// TestNoStockSpawnInProductionSources guards the clean-room runtime rule:
// production compiler files must not import os/exec or reference the old
// element probe/global token position state.
func TestNoStockSpawnInProductionSources(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{"os/exec", "exec.Command", "os.StartProcess", "probeElements", "tokPos"} {
			if bytes.Contains(data, []byte(forbidden)) {
				t.Errorf("%s contains forbidden production reference %q", name, forbidden)
			}
		}
	}
}
