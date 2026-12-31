package session_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/session"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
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
	if _, _, stores := store.Counters(); stores != 1 {
		t.Fatalf("after miss stores = %d, want 1", stores)
	}
	if res1.CacheHit {
		t.Fatal("first compile must report CacheHit=false (Phase 11.5 pairing telemetry)")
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
	if !res2.CacheHit {
		t.Fatal("second compile must report CacheHit=true (Phase 11.5 pairing telemetry)")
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
	if hits, misses, stores := store.Counters(); hits != 1 || misses != 2 || stores != 2 {
		t.Errorf("after mutation counters hits=%d misses=%d stores=%d, want 1/2/2", hits, misses, stores)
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

// TestCompileL3EditorSessionBust pins the 2026-12-30 PVZ
// first-launch kick fix: compiled output embeds the Res
// registration suffix (rerolled per editor module load), but
// the semantic digest canonicalizes it away — so the L3 key
// carries the volatile token + suffix. Same suffix hits;
// rerolled suffix misses; rerolled again hits the new entry.
func TestCompileL3EditorSessionBust(t *testing.T) {
	store, err := blobstore.Open(blobstore.DefaultPolicy(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	genFor := func(suffix string) *toolchain.Generation {
		doc := []byte(`{"NameSpace":{"Name":"QUJD","UIDSeed":7},"FileSpaces":[{"Path":"Lib.fcc","Symbol":{"Components":[],"Events":[],"APIs":[],"Enums":[],"Graphs":[{"ID":"EDITOR_GEN_RESOURCE_REGISTERATION_ID` + suffix + `","Name":"Res","Props":[]}]}}]}`)
		ed, err := toolchain.ParseEditorSnapshot(doc, toolchain.DefaultEditorContract())
		if err != nil {
			t.Fatal(err)
		}
		g := toolchain.NewGenerationFull("test", fakeMirror(),
			[]source.File{{Path: "Lib.fcc", Bytes: []byte(libSrc)}}, nil, "stable:x", ed)
		g.EditorVolatile = "generation:tok"
		return g
	}
	req := func(gen *toolchain.Generation) session.Request {
		return session.Request{
			Generation: gen, Files: projectFiles(),
			Mode: session.ModeFull, Manifest: true, Cache: store,
		}
	}
	compile := func(gen *toolchain.Generation) bool {
		res := session.Compile(req(gen))
		if res.Diags.HasErrors() {
			t.Fatalf("compile diags: %v", res.Diags.Items())
		}
		return res.CacheHit
	}
	if compile(genFor("aaa111")) {
		t.Fatal("first compile must miss")
	}
	if !compile(genFor("aaa111")) {
		t.Fatal("same-session compile must hit")
	}
	if compile(genFor("bbb222")) {
		t.Fatal("rerolled Res suffix (new editor session) must miss")
	}
	if !compile(genFor("bbb222")) {
		t.Fatal("second compile under the new suffix must hit")
	}
	if hits, misses, stores := store.Counters(); hits != 2 || misses != 2 || stores != 2 {
		t.Fatalf("counters hits=%d misses=%d stores=%d, want 2/2/2", hits, misses, stores)
	}
}

// TestCompileL3CacheNamespaceBustsKey pins the producer
// namespace contract: identical inputs under a different
// CacheNamespace (backend ProducerVersion, bumped whenever
// emitted bytes change) must miss — an upgraded compiler
// must never serve a previous version's bundle from L3.
func TestCompileL3CacheNamespaceBustsKey(t *testing.T) {
	store, err := blobstore.Open(blobstore.DefaultPolicy(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	req := func(ns string) session.Request {
		return session.Request{
			Generation: fakeGeneration(), Files: projectFiles(),
			Mode: session.ModeFull, Manifest: true, Cache: store,
			CacheNamespace: ns,
		}
	}
	if res := session.Compile(req("prod-v1")); res.Diags.HasErrors() {
		t.Fatalf("v1 compile: %v", res.Diags.Items())
	}
	if hits, _, stores := store.Counters(); hits != 0 || stores != 1 {
		t.Fatalf("after v1 miss: hits=%d stores=%d, want 0/1", hits, stores)
	}
	if res := session.Compile(req("prod-v2")); res.Diags.HasErrors() {
		t.Fatalf("v2 compile: %v", res.Diags.Items())
	}
	if hits, _, stores := store.Counters(); hits != 0 || stores != 2 {
		t.Fatalf("v2 must miss v1 entry: hits=%d stores=%d, want 0/2", hits, stores)
	}
	if res := session.Compile(req("prod-v2")); res.Diags.HasErrors() {
		t.Fatalf("v2 cached compile: %v", res.Diags.Items())
	}
	if hits, _, _ := store.Counters(); hits != 1 {
		t.Fatalf("second v2 compile hits = %d, want 1", hits)
	}
}
