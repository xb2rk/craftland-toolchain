package compiler

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/incremental"
	"craftland/compiler/internal/syntax"
)

func TestParseCacheOnlyReparsesChangedFile(t *testing.T) {
	root := hermeticRepoRoot(t)
	work := t.TempDir()
	assets := filepath.Join(work, "Assets")
	if err := copyDir(filepath.Join(root, "compiler", "testdata", "fixtures", "mini", "Assets"), assets); err != nil {
		t.Fatal(err)
	}
	cacheDir := t.TempDir()
	cache := incremental.OpenParseCache(cacheDir)
	scope := "hermetic-test-1.0"
	ctx := context.Background()

	if _, err := buildProjectIndexCached(ctx, assets, true, nil, 2, cache, scope); err != nil {
		t.Fatal(err)
	}
	first := cache.Stats()
	if first.Misses != 5 || first.Hits != 0 || first.Stores != 5 {
		t.Fatalf("first build stats = %+v, want 5 misses/stores", first)
	}

	idxA, err := buildProjectIndexCached(ctx, assets, true, nil, 2, cache, scope)
	if err != nil {
		t.Fatal(err)
	}
	second := cache.Stats()
	if second.Hits-first.Hits != 5 || second.Misses-first.Misses != 0 {
		t.Fatalf("warm build delta = hits %d misses %d, want 5/0", second.Hits-first.Hits, second.Misses-first.Misses)
	}

	// Edit exactly one source file: only that file may be parsed again.
	edited := filepath.Join(assets, "Alias.fcc")
	data, err := os.ReadFile(edited)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(edited, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	idxB, err := buildProjectIndexCached(ctx, assets, true, nil, 2, cache, scope)
	if err != nil {
		t.Fatal(err)
	}
	third := cache.Stats()
	if third.Hits-second.Hits != 4 || third.Misses-second.Misses != 1 {
		t.Fatalf("warm-edit delta = hits %d misses %d, want 4/1", third.Hits-second.Hits, third.Misses-second.Misses)
	}
	if len(idxB.Order) != len(idxA.Order) {
		t.Fatalf("order changed: %v vs %v", idxA.Order, idxB.Order)
	}
	for _, path := range idxA.Order {
		if path == "Alias.fcc" {
			continue
		}
		if !reflect.DeepEqual(idxA.Files[path], idxB.Files[path]) {
			t.Fatalf("unchanged file %s index differs after cache restore", path)
		}
	}

	// A different dialect/scope must never serve entries from another dialect.
	missesBefore := cache.Stats().Misses
	if _, err := buildProjectIndexCached(ctx, assets, true, nil, 1, cache, "other-dialect"); err != nil {
		t.Fatal(err)
	}
	if got := cache.Stats().Misses - missesBefore; got != 5 {
		t.Fatalf("cross-dialect misses = %d, want 5", got)
	}
}

func TestParseCacheCorruptEntryRemovedAndRebuilt(t *testing.T) {
	root := hermeticRepoRoot(t)
	assets := filepath.Join(root, "compiler", "testdata", "fixtures", "mini", "Assets")
	cacheDir := t.TempDir()
	cache := incremental.OpenParseCache(cacheDir)
	scope := "hermetic-test-1.0"
	ctx := context.Background()
	if _, err := buildProjectIndexCached(ctx, assets, true, nil, 2, cache, scope); err != nil {
		t.Fatal(err)
	}
	entries, err := filepath.Glob(filepath.Join(cacheDir, "*", "*.bin"))
	if err != nil || len(entries) != 5 {
		t.Fatalf("cache entries = %v (err %v), want 5", entries, err)
	}
	if err := os.WriteFile(entries[0], []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := cache.Stats()
	if _, err := buildProjectIndexCached(ctx, assets, true, nil, 2, cache, scope); err != nil {
		t.Fatal(err)
	}
	after := cache.Stats()
	if after.Hits-before.Hits != 4 || after.Misses-before.Misses != 1 {
		t.Fatalf("corrupt rebuild delta = hits %d misses %d, want 4/1", after.Hits-before.Hits, after.Misses-before.Misses)
	}
	before = cache.Stats()
	if _, err := buildProjectIndexCached(ctx, assets, true, nil, 2, cache, scope); err != nil {
		t.Fatal(err)
	}
	final := cache.Stats()
	if final.Hits-before.Hits != 5 || final.Misses-before.Misses != 0 {
		t.Fatalf("post-rebuild delta = hits %d misses %d, want 5/0", final.Hits-before.Hits, final.Misses-before.Misses)
	}
}

func TestParseCacheSkipsParseErrorsAndBadEntries(t *testing.T) {
	work := t.TempDir()
	assets := filepath.Join(work, "Assets")
	if err := os.MkdirAll(assets, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assets, "Broken.fcg"), []byte("static graph {"), 0o644); err != nil {
		t.Fatal(err)
	}
	cacheDir := t.TempDir()
	cache := incremental.OpenParseCache(cacheDir)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		idx, err := buildProjectIndexCached(ctx, assets, true, nil, 1, cache, "scope")
		if err != nil {
			t.Fatal(err)
		}
		if idx.Files["Broken.fcg"].ParseErrs == 0 {
			t.Fatal("expected parse error to be recorded")
		}
	}
	stats := cache.Stats()
	if stats.Hits != 0 || stats.Misses != 2 || stats.Stores != 0 {
		t.Fatalf("parse-error cache stats = %+v, want no hits/stores", stats)
	}

	// Truncated and trailing-data entries are rejected and removed.
	tree := &syntax.Node{Kind: syntax.KindSourceFile, Children: []*syntax.Node{{Kind: syntax.KindNone, Tok: "x", TokType: syntax.TokKind(1), Channel: 0, Line: 1, Col: 0}}}
	fi := &syntax.FileIndex{
		Path:         "Test.fcg",
		RefNames:     []string{"x"},
		SourceDigest: "digest",
		GraphTree:    tree,
	}
	entry, err := incremental.EncodeParseEntry("digest", "scope", fi, tree)
	if err != nil {
		t.Fatal(err)
	}
	key := incremental.ParseCacheKey("scope", "digest")
	cache = incremental.OpenParseCache(cacheDir)
	if err := os.MkdirAll(filepath.Dir(cache.Path(key)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cache.Path(key), append(entry, 0), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := cache.Load(key, "digest", "scope"); ok {
		t.Fatal("entry with trailing data accepted")
	}
	if _, err := os.Stat(cache.Path(key)); !os.IsNotExist(err) {
		t.Fatalf("corrupt trailing entry not removed: %v", err)
	}
	cache.Store(key, "digest", "scope", fi, tree)
	got, ok := cache.Load(key, "digest", "scope")
	if !ok || !reflect.DeepEqual(got, fi) {
		t.Fatalf("round-trip index = %+v (ok=%v), want %+v", got, ok, fi)
	}
	if _, ok := cache.Load(key, "other", "scope"); ok {
		t.Fatal("entry served for wrong content digest")
	}
}

func TestHermeticCompileWithParseCache(t *testing.T) {
	in, tc := hermeticFixture(t, "mini")
	cacheDir := filepath.Join(t.TempDir(), "l1")
	opts := contract.CompileOptions{Workers: 2, ParseCacheDir: cacheDir}
	backend := NewBackendWithRegistry(tc.Registry)
	first, err := backend.Compile(context.Background(), in, opts)
	if err != nil {
		t.Fatalf("first compile: %v", err)
	}
	second, err := backend.Compile(context.Background(), in, opts)
	if err != nil {
		t.Fatalf("second compile: %v", err)
	}
	if first.Identity != second.Identity || !reflect.DeepEqual(first.Proof, second.Proof) {
		t.Fatal("cached compile changed identity/proof")
	}
	for name, data := range first.Files {
		if !bytes.Equal(second.Files[name], data) {
			t.Fatalf("cached compile changed %s", name)
		}
	}
	entries, err := filepath.Glob(filepath.Join(cacheDir, "*", "*.bin"))
	if err != nil || len(entries) != 5 {
		t.Fatalf("L1 entries = %v (err %v), want 5", entries, err)
	}
}
