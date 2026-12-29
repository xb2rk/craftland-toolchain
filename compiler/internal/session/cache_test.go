package session_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/session"
	"craftland/compiler/internal/source"
)

// TestCompileL3CacheHitMissAndCorrupt pins the 9.1b contract:
// second identical compile is served from the store with a
// byte-identical bundle and a live oracle; a changed source
// byte busts the key; a corrupted entry fails closed to a
// full recompile.
func TestCompileL3CacheHitMissAndCorrupt(t *testing.T) {
	store, err := blobstore.Open(blobstore.DefaultPolicy(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	req := func(files []source.File) session.Request {
		return session.Request{
			Generation: fakeGeneration(), Files: files,
			Mode: session.ModeFull, Manifest: true, Cache: store,
		}
	}
	files := projectFiles()

	res1 := session.Compile(req(files))
	if res1.Diags.HasErrors() {
		t.Fatalf("first compile diags: %v", res1.Diags.Items())
	}
	// Cold compile publishes 2 L2 entries (one per file) + 1 L3.
	if _, _, stores := store.Counters(); stores != 3 {
		t.Fatalf("after miss stores = %d, want 3 (2xL2 + L3)", stores)
	}

	res2 := session.Compile(req(files))
	if res2.Diags.HasErrors() {
		t.Fatalf("cached compile diags: %v", res2.Diags.Items())
	}
	if hits, _, _ := store.Counters(); hits != 1 {
		t.Fatalf("second compile hits = %d, want 1 (L3 hit)", hits)
	}
	if res2.ReturnOracle == nil {
		t.Fatal("cache hit must carry the same-compile oracle")
	}
	if len(res1.Bundle.Files) != len(res2.Bundle.Files) {
		t.Fatalf("bundle sizes differ: %d vs %d", len(res1.Bundle.Files), len(res2.Bundle.Files))
	}
	for name, data := range res1.Bundle.Files {
		if !bytes.Equal(data, res2.Bundle.Files[name]) {
			t.Errorf("cached bundle file %s differs", name)
		}
	}

	// A changed source byte changes the snapshot digest: miss
	// and a fresh publish.
	mutated := projectFiles()
	mutated[1].Bytes = append(append([]byte(nil), mutated[1].Bytes...), '\n')
	res3 := session.Compile(req(mutated))
	if res3.Diags.HasErrors() {
		t.Fatalf("mutated compile diags: %v", res3.Diags.Items())
	}
	// Mutation compile: L3 miss + Main L2 miss, Types L2 hit;
	// publishes Main L2 + L3 again.
	if hits, misses, stores := store.Counters(); hits != 2 || misses != 5 || stores != 5 {
		t.Errorf("after mutation counters hits=%d misses=%d stores=%d, want 2/5/5", hits, misses, stores)
	}

	// Corrupt the stored entry: integrity failure must fall
	// back to a full compile (and the bundle stays correct).
	var blobPath string
	_ = filepath.WalkDir(filepath.Join(store.Policy.Root, "blobs"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(p) == ".bin" && blobPath == "" {
			blobPath = p
		}
		return nil
	})
	if blobPath == "" {
		t.Fatal("no blob file found to corrupt")
	}
	raw, err := os.ReadFile(blobPath)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0xff
	if err := os.WriteFile(blobPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	res4 := session.Compile(req(files))
	if res4.Diags.HasErrors() {
		t.Fatalf("post-corruption compile diags: %v", res4.Diags.Items())
	}
	for name, data := range res1.Bundle.Files {
		if !bytes.Equal(data, res4.Bundle.Files[name]) {
			t.Errorf("post-corruption bundle file %s differs", name)
		}
	}
}
