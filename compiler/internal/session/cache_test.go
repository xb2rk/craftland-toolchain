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
	// Dedup fan-out: stores counts index + per-file + L2
	// blobs, not compiles.
	if _, _, stores := store.Counters(); stores < 1 {
		t.Fatalf("after miss stores = %d, want >=1", stores)
	}
	if res1.CacheHit {
		t.Fatal("first compile must report CacheHit=false (pairing telemetry)")
	}

	res2 := session.Compile(req(files))
	if res2.Diags.HasErrors() {
		t.Fatalf("cached compile diags: %v", res2.Diags.Items())
	}
	if hits, _, _ := store.Counters(); hits < 1 {
		t.Fatalf("second compile hits = %d, want >=1 (L3 hit)", hits)
	}
	if res2.ReturnOracle == nil {
		t.Fatal("cache hit must carry the same-compile oracle")
	}
	if !res2.CacheHit {
		t.Fatal("second compile must report CacheHit=true (pairing telemetry)")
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
	if res3.CacheHit {
		t.Errorf("mutated sources must miss L3")
	}

	// Corrupt every stored blob (index, file blobs, L2):
	// integrity failure must fall back to a full compile
	// (and the bundle stays correct).
	flipped := 0
	_ = filepath.WalkDir(filepath.Join(store.Policy.Root, "blobs"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".bin" {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil || len(raw) == 0 {
			return nil
		}
		raw[len(raw)-1] ^= 0xff
		if err := os.WriteFile(p, raw, 0o644); err == nil {
			flipped++
		}
		return nil
	})
	if flipped == 0 {
		t.Fatal("no blob files found to corrupt")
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

// TestCompileL2EmitReuse pins the per-graph emit cache
// (L2) and per-file dedup (L3 v3) contracts on a two-graph
// project: a comment-only edit to one graph file re-emits
// only that graph (other graph hits L2), a comment-only
// edit to the shared header re-emits nothing (both graphs
// hit L2), stored-blob growth per edit is a handful of
// blobs instead of a full bundle copy, and every result
// is byte-identical to a cache-free compile.
func TestCompileL2EmitReuseAndDedup(t *testing.T) {
	store, err := blobstore.Open(blobstore.DefaultPolicy(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	extra := []byte(`import "Lib.fcc" as Lib
import "./Types.fcc" as Types
import "./Main.fcg" as Main

static graph Extra {
  func Ping() int {
    return Main.Bump()
  }
}
`)
	base := []source.File{
		{Path: "Assets/Types.fcc", Bytes: []byte(typesSrc)},
		{Path: "Assets/Main.fcg", Bytes: []byte(mainSrc)},
		{Path: "Assets/Extra.fcg", Bytes: extra},
	}
	req := func(files []source.File, st *blobstore.Store) session.Request {
		return session.Request{
			Generation: fakeGeneration(), Files: files,
			Mode: session.ModeFull, Manifest: true, Cache: st,
		}
	}
	eqBundle := func(a, b session.Result) {
		t.Helper()
		if len(a.Bundle.Files) != len(b.Bundle.Files) {
			t.Fatalf("bundle file counts differ: %d vs %d", len(a.Bundle.Files), len(b.Bundle.Files))
		}
		for name, data := range a.Bundle.Files {
			if !bytes.Equal(data, b.Bundle.Files[name]) {
				t.Errorf("bundle file %s differs from cache-free compile", name)
			}
		}
	}
	stores := func() int64 { _, _, s := store.Counters(); return s }

	r1 := session.Compile(req(base, store))
	if r1.Diags.HasErrors() {
		t.Fatalf("cold compile: %v", r1.Diags.Items())
	}
	coldStores := stores()
	if coldStores < 4 {
		t.Fatalf("cold stores = %d, want fan-out (>=2 L2 + files + index)", coldStores)
	}

	// Comment-only edit to Main.fcg: only Main re-emits.
	edited := append([]source.File(nil), base...)
	edited[1].Bytes = append(append([]byte(nil), base[1].Bytes...), []byte("\n// l2 probe comment\n")...)
	r2 := session.Compile(req(edited, store))
	if r2.Diags.HasErrors() {
		t.Fatalf("comment-edit compile: %v", r2.Diags.Items())
	}
	if delta := stores() - coldStores; delta > 4 {
		t.Errorf("comment edit stored %d blobs, want <=4 (1 L2 + index + changed files)", delta)
	}
	r2n := session.Compile(req(edited, nil))
	if r2n.Diags.HasErrors() {
		t.Fatalf("cache-free edited compile: %v", r2n.Diags.Items())
	}
	eqBundle(r2, r2n)

	// Comment-only edit to the shared header: both graphs
	// hit L2; only the new L3 index is stored.
	edited2 := append([]source.File(nil), edited...)
	edited2[0].Bytes = append(append([]byte(nil), edited[0].Bytes...), []byte("\n// header probe comment\n")...)
	before := stores()
	r3 := session.Compile(req(edited2, store))
	if r3.Diags.HasErrors() {
		t.Fatalf("header-comment compile: %v", r3.Diags.Items())
	}
	if delta := stores() - before; delta > 3 {
		t.Errorf("header comment stored %d blobs, want <=3 (index only + slack)", delta)
	}
	r3n := session.Compile(req(edited2, nil))
	if r3n.Diags.HasErrors() {
		t.Fatalf("cache-free header-edit compile: %v", r3n.Diags.Items())
	}
	eqBundle(r3, r3n)

	// Line inserted above Main.Bump: Extra's cached message
	// embeds Bump's position string (FuncCaller_ID), so
	// Extra must miss L2 and re-emit (regression pin for the
	// PVZ LiveOpsMetrics validate-link failure, 2027-01-01).
	// Without the position digest in the key this compile
	// either fails validate or produces a stale bundle.
	edited3 := append([]source.File(nil), edited2...)
	edited3[1].Bytes = append([]byte("\n"), edited2[1].Bytes...)
	before = stores()
	r4 := session.Compile(req(edited3, store))
	if r4.Diags.HasErrors() {
		t.Fatalf("line-insert compile: %v", r4.Diags.Items())
	}
	if delta := stores() - before; delta < 3 {
		t.Errorf("line insert stored %d blobs, want >=3 (Main L2 + Extra L2 + index)", delta)
	}
	r4n := session.Compile(req(edited3, nil))
	if r4n.Diags.HasErrors() {
		t.Fatalf("cache-free line-insert compile: %v", r4n.Diags.Items())
	}
	eqBundle(r4, r4n)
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
	if _, _, stores := store.Counters(); stores < 2 {
		t.Fatalf("stores = %d, want >=2 (one per editor session)", stores)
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
	} else if res.CacheHit {
		t.Fatal("first v1 compile must miss")
	}
	if res := session.Compile(req("prod-v2")); res.Diags.HasErrors() {
		t.Fatalf("v2 compile: %v", res.Diags.Items())
	} else if res.CacheHit {
		t.Fatal("v2 must miss v1 entry")
	}
	if res := session.Compile(req("prod-v2")); res.Diags.HasErrors() {
		t.Fatalf("v2 cached compile: %v", res.Diags.Items())
	} else if !res.CacheHit {
		t.Fatal("second v2 compile must hit")
	}
}
