package studiowrap

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/backend"
	"craftland/compiler/cache"
	"craftland/compiler/contract"
)

func TestFastFingerprintStableAndSensitive(t *testing.T) {
	h := newHarness(t)
	toolchainDir := filepath.Dir(h.stock)
	// A toolchain library file participates in the fingerprint even
	// though it is never read on the fast path.
	if err := os.WriteFile(filepath.Join(toolchainDir, "Lib.fcc"), []byte("component C {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fp1, err := fastFingerprint(context.Background(), h.assets, h.egen, h.stock, toolchainDir)
	if err != nil {
		t.Fatal(err)
	}
	fp2, err := fastFingerprint(context.Background(), h.assets, h.egen, h.stock, toolchainDir)
	if err != nil {
		t.Fatal(err)
	}
	if fp1 == "" || fp1 != fp2 {
		t.Fatalf("fingerprint unstable: %q vs %q", fp1, fp2)
	}
	// Source edit (size change) must change it.
	if err := os.WriteFile(filepath.Join(h.assets, "Main.fcg"), []byte("static graph Main {\n  Count int = 2\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fp3, err := fastFingerprint(context.Background(), h.assets, h.egen, h.stock, toolchainDir)
	if err != nil {
		t.Fatal(err)
	}
	if fp3 == fp1 {
		t.Fatal("fingerprint unchanged after source edit")
	}
	// Toolchain library edit must change it too.
	if err := os.WriteFile(filepath.Join(toolchainDir, "Lib.fcc"), []byte("component C { X int }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fp4, err := fastFingerprint(context.Background(), h.assets, h.egen, h.stock, toolchainDir)
	if err != nil {
		t.Fatal(err)
	}
	if fp4 == fp3 {
		t.Fatal("fingerprint unchanged after toolchain edit")
	}
}

// TestServeFastIdentityHitSkipsLoad pins the Theme: with a matching
// stat fingerprint and a stored identity, a Preview serve run is
// served from L3 without loading the snapshot at all (zero load and
// compile calls on the backend), and FC_FAST_IDENTITY=off disables it.
func TestServeFastIdentityHitSkipsLoad(t *testing.T) {
	h := newHarness(t)
	h.env["FC_FAST_IDENTITY"] = "" // harness defaults it off; enable here
	comp := newFakeCompiler()
	runner := &fakeRunner{}

	store, err := cache.Open(h.cacheRoot)
	if err != nil {
		t.Fatal(err)
	}
	in := fakeInputs(backend.LoadOptions{
		ProjectID:    filepath.Base(h.root),
		Kind:         contract.InvocationPreview,
		Root:         h.root,
		AssetsDir:    h.assets,
		EditorGenDir: h.egen,
		CompilerPath: h.stock,
		ToolchainDir: filepath.Dir(h.stock),
		Debug:        true,
	})
	bundle := fakeBundle(in, comp.Name(), comp.Version(), comp.files)
	if err := store.Put(bundle); err != nil {
		t.Fatal(err)
	}
	fp, err := fastFingerprint(context.Background(), h.assets, h.egen, h.stock, filepath.Dir(h.stock))
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := fastManifestPath(h.cacheRoot, fastProjectKey(h.root, h.assets, h.egen, h.stock))
	if err := writeFastManifest(manifestPath, fastManifest{Fingerprint: fp, Identity: bundle.Identity}); err != nil {
		t.Fatal(err)
	}

	code := Run(context.Background(), h.config(comp, runner))
	if code != 0 {
		t.Fatalf("fast serve exit = %d, want 0", code)
	}
	loads, compiles := comp.counts()
	if loads != 0 || compiles != 0 {
		t.Fatalf("fast path must skip backend load/compile, got loads=%d compiles=%d", loads, compiles)
	}
	events := h.events(t)
	if len(events) == 0 || events[len(events)-1].Route != "emitter-cache-hit" {
		t.Fatalf("expected emitter-cache-hit route, got %+v", events)
	}
	if _, err := os.Stat(filepath.Join(h.outAbs(), "ScriptManifest.json")); err != nil {
		t.Fatalf("expected output written on fast hit: %v", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("stock runner must not run on fast hit, calls=%d", len(runner.calls))
	}

	// Kill-switch: FC_FAST_IDENTITY=off goes through the full load.
	h.env["FC_FAST_IDENTITY"] = "off"
	code = Run(context.Background(), h.config(comp, runner))
	if code != 0 {
		t.Fatalf("full serve exit = %d, want 0", code)
	}
	loads, _ = comp.counts()
	if loads == 0 {
		t.Fatal("FC_FAST_IDENTITY=off must load the snapshot")
	}
}
