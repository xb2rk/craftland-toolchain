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
	"sync"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/testenv"
)

func hermeticRepoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func hermeticEnv(t *testing.T) (string, testenv.Toolchain, string) {
	t.Helper()
	root := hermeticRepoRoot(t)
	tc, err := testenv.NewToolchain(root)
	if err != nil {
		t.Fatal(err)
	}
	editorGen := t.TempDir()
	if err := testenv.WriteEditorGen(editorGen); err != nil {
		t.Fatal(err)
	}
	return root, tc, editorGen
}

func hermeticFixture(t *testing.T, fixture string) (contract.PreparedInputs, testenv.Toolchain) {
	t.Helper()
	root, tc, editorGen := hermeticEnv(t)
	in, _, err := testenv.Load(root, fixture, editorGen, tc)
	if err != nil {
		t.Fatalf("load hermetic fixture: %v", err)
	}
	return in, tc
}

func TestHermeticCompileMini(t *testing.T) {
	in, tc := hermeticFixture(t, "mini")
	bundle, err := NewBackendWithRegistry(tc.Registry).Compile(context.Background(), in, contract.CompileOptions{Workers: 2})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if !bundle.Validation.Valid {
		t.Fatalf("validator rejected bundle: %+v", bundle.Validation)
	}
	if len(bundle.Files) != 6 {
		t.Fatalf("files = %d, want 6", len(bundle.Files))
	}
}

func TestHermeticCompileCanceledContext(t *testing.T) {
	in, tc := hermeticFixture(t, "mini")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewBackendWithRegistry(tc.Registry).Compile(ctx, in, contract.CompileOptions{Workers: 2})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Compile canceled context error = %v, want context.Canceled", err)
	}
}

func TestHermeticCompileDeterministicAcrossWorkers(t *testing.T) {
	in, tc := hermeticFixture(t, "mini")
	backend := NewBackendWithRegistry(tc.Registry)
	var base contract.VerifiedBundle
	for i, workers := range []int{1, 2, 4, 8, 1} {
		bundle, err := backend.Compile(context.Background(), in, contract.CompileOptions{Workers: workers})
		if err != nil {
			t.Fatalf("workers=%d: %v", workers, err)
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

func TestHermeticBuiltinIndexCacheReuses(t *testing.T) {
	in, tc := hermeticFixture(t, "mini")
	key := builtinCacheKey{
		compilerHash:  in.CompilerHash,
		librariesHash: in.LibrariesHash,
		mirrorHash:    in.MirrorHash,
	}
	a, err := loadBuiltinIndex(tc.Dir, key)
	if err != nil {
		t.Fatal(err)
	}
	b, err := loadBuiltinIndex(tc.Dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("builtin index cache returned two different parsed instances")
	}
}

func TestHermeticConcurrentCompiles(t *testing.T) {
	in, tc := hermeticFixture(t, "mini")
	backend := NewBackendWithRegistry(tc.Registry)
	const runs = 4
	bundles := make([]contract.VerifiedBundle, runs)
	errs := make([]error, runs)
	var wg sync.WaitGroup
	wg.Add(runs)
	for i := 0; i < runs; i++ {
		i := i
		go func() {
			defer wg.Done()
			bundles[i], errs[i] = backend.Compile(context.Background(), in, contract.CompileOptions{Workers: 2})
		}()
	}
	wg.Wait()
	for i := 0; i < runs; i++ {
		if errs[i] != nil {
			t.Fatalf("run %d: %v", i, errs[i])
		}
		if bundles[i].Identity != bundles[0].Identity {
			t.Fatalf("run %d: identity changed", i)
		}
		if !reflect.DeepEqual(bundles[i].Proof, bundles[0].Proof) {
			t.Fatalf("run %d: proof changed", i)
		}
		for name, want := range bundles[0].Files {
			if !bytes.Equal(bundles[i].Files[name], want) {
				t.Fatalf("run %d: file %s differs", i, name)
			}
		}
	}
}

func TestHermeticCompileImplicitEnums(t *testing.T) {
	in, tc := hermeticFixture(t, "enums")
	bundle, err := NewBackendWithRegistry(tc.Registry).Compile(context.Background(), in, contract.CompileOptions{Workers: 2})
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

func TestHermeticMissingImplicitEnumFailsClosed(t *testing.T) {
	_, tc, editorGen := hermeticEnv(t)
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
	in, _, err := testenv.LoadProject(work, editorGen, tc)
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewBackendWithRegistry(tc.Registry).Compile(context.Background(), in, contract.CompileOptions{Workers: 1})
	if err == nil || !strings.Contains(err.Error(), "missing reviewed implicit enum values in dialect hermetic-test-1.0: VFXType.Sphere") {
		t.Fatalf("error = %v, want fail-closed missing implicit enum", err)
	}
}

func TestHermeticCompileRejectsInvalidFixture(t *testing.T) {
	in, tc := hermeticFixture(t, "invalid")
	bundle, err := NewBackendWithRegistry(tc.Registry).Compile(context.Background(), in, contract.CompileOptions{Workers: 1})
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
	if len(bundle.Files) != 0 {
		t.Fatalf("failed compile returned %d files", len(bundle.Files))
	}
}

func TestHermeticGoldenMini(t *testing.T) {
	in, tc := hermeticFixture(t, "mini")
	bundle, err := NewBackendWithRegistry(tc.Registry).Compile(context.Background(), in, contract.CompileOptions{Workers: 2})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", "mini-hermetic.json"))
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

func TestHermeticCompileDetectsSnapshotDrift(t *testing.T) {
	root, tc, editorGen := hermeticEnv(t)
	work := t.TempDir()
	if err := copyDir(filepath.Join(root, "compiler", "testdata", "fixtures", "mini", "Assets"), filepath.Join(work, "Assets")); err != nil {
		t.Fatal(err)
	}
	in, _, err := testenv.LoadProject(work, editorGen, tc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "Assets", "Lib.fcg"),
		[]byte("static graph Lib {\n  Count int = 1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = NewBackendWithRegistry(tc.Registry).Compile(context.Background(), in, contract.CompileOptions{Workers: 1})
	if err == nil || !strings.Contains(err.Error(), "snapshot") {
		t.Fatalf("stale snapshot error = %v, want snapshot drift", err)
	}
}
