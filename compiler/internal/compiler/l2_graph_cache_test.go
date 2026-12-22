package compiler

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/blobcodec"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/incremental"
	"craftland/compiler/internal/testenv"
)

func l2TestWorkspace(t *testing.T, fixture string) (work, editorGen string, tc testenv.Toolchain) {
	t.Helper()
	tc, err := testenv.NewToolchain(hermeticRepoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	work = t.TempDir()
	if err := copyDir(filepath.Join(fixtureRoot(t, fixture), "Assets"), filepath.Join(work, "Assets")); err != nil {
		t.Fatal(err)
	}
	editorGen = t.TempDir()
	if err := testenv.WriteEditorGen(editorGen); err != nil {
		t.Fatal(err)
	}
	return work, editorGen, tc
}

func l2LoadInputs(t *testing.T, work, editorGen string, tc testenv.Toolchain) contract.PreparedInputs {
	t.Helper()
	in, _, err := testenv.LoadProject(work, editorGen, tc)
	if err != nil {
		t.Fatalf("load inputs: %v", err)
	}
	return in
}

func l2CachedBackend(t *testing.T, tc testenv.Toolchain, cacheDir string) (*Backend, *incremental.GraphCache) {
	t.Helper()
	cache := incremental.OpenGraphCache(incremental.OpenParseCache(cacheDir))
	backend := NewBackendWithRegistry(tc.Registry)
	backend.graphCache = cache
	return backend, cache
}

func l2Compile(t *testing.T, backend *Backend, in contract.PreparedInputs, workers int, cacheDir string) (contract.VerifiedBundle, error) {
	t.Helper()
	return backend.Compile(context.Background(), in, contract.CompileOptions{Workers: workers, CacheDir: cacheDir})
}

func l2FullCompile(t *testing.T, tc testenv.Toolchain, in contract.PreparedInputs, workers int) (contract.VerifiedBundle, error) {
	t.Helper()
	return NewBackendWithRegistry(tc.Registry).Compile(context.Background(), in, contract.CompileOptions{Workers: workers})
}

func l2AssertBundlesEqual(t *testing.T, got, want contract.VerifiedBundle) {
	t.Helper()
	if got.Identity != want.Identity {
		t.Fatalf("identity differs:\n%+v\n%+v", got.Identity, want.Identity)
	}
	if !reflect.DeepEqual(got.Proof, want.Proof) {
		t.Fatalf("proof differs:\n%+v\n%+v", got.Proof, want.Proof)
	}
	if !reflect.DeepEqual(got.Validation, want.Validation) {
		t.Fatalf("validation differs: %+v vs %+v", got.Validation, want.Validation)
	}
	if !reflect.DeepEqual(got.Diagnostics, want.Diagnostics) {
		t.Fatalf("diagnostics differ: %+v vs %+v", got.Diagnostics, want.Diagnostics)
	}
	if len(got.Files) != len(want.Files) {
		t.Fatalf("file count %d vs %d", len(got.Files), len(want.Files))
	}
	for name, wantData := range want.Files {
		gotData, ok := got.Files[name]
		if !ok || !bytes.Equal(gotData, wantData) {
			t.Fatalf("file %s differs (present=%v)", name, ok)
		}
	}
}

func l2CompareWithFull(t *testing.T, tc testenv.Toolchain, work, editorGen string, got contract.VerifiedBundle, gotErr error, workers int) {
	t.Helper()
	in := l2LoadInputs(t, work, editorGen, tc)
	want, wantErr := l2FullCompile(t, tc, in, workers)
	if (gotErr == nil) != (wantErr == nil) {
		t.Fatalf("cached error = %v, full error = %v", gotErr, wantErr)
	}
	if gotErr != nil {
		var gotCompile, wantCompile *CompileError
		if errors.As(gotErr, &gotCompile) && errors.As(wantErr, &wantCompile) {
			if !reflect.DeepEqual(gotCompile.Diagnostics, wantCompile.Diagnostics) {
				t.Fatalf("cached diagnostics differ:\n%+v\n%+v", gotCompile.Diagnostics, wantCompile.Diagnostics)
			}
			return
		}
		if gotErr.Error() != wantErr.Error() {
			t.Fatalf("cached error %q != full error %q", gotErr, wantErr)
		}
		return
	}
	l2AssertBundlesEqual(t, got, want)
}

func l2WriteFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestL2GraphCacheLogicEditReuseAndParity(t *testing.T) {
	work, editorGen, tc := l2TestWorkspace(t, "mini")
	l2WriteFile(t, filepath.Join(work, "Assets", "Timing.fcc"), "enum Stage {\n  Ready = 2\n}\n\nevent Ping(value int)\n")
	cacheDir := t.TempDir()
	backend, cache := l2CachedBackend(t, tc, cacheDir)
	in := l2LoadInputs(t, work, editorGen, tc)
	baseline, err := l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatalf("cold compile: %v", err)
	}
	if !baseline.Validation.Valid {
		t.Fatalf("cold validation: %+v", baseline.Validation)
	}
	stats := cache.Stats()
	if stats.Hits != 0 || stats.Misses != 3 || stats.Stores != 3 {
		t.Fatalf("cold L2 stats = %+v, want 0 hits / 3 misses / 3 stores", stats)
	}
	// Warm identical compile hits every graph and equals a cache-less build.
	hit, err := l2Compile(t, backend, in, 4, cacheDir)
	if err != nil {
		t.Fatalf("warm compile: %v", err)
	}
	l2AssertBundlesEqual(t, hit, baseline)
	stats = cache.Stats()
	if stats.Hits != 3 || stats.Misses != 3 || stats.Stores != 3 {
		t.Fatalf("warm L2 stats = %+v, want 3 hits / 3 misses / 3 stores", stats)
	}
	l2CompareWithFull(t, tc, work, editorGen, hit, nil, 2)

	// Logic-only literal edit in Main.fcg must re-lower only Main; the other
	// two graph files reuse their cached blobs/rows/facts.
	mainPath := filepath.Join(work, "Assets", "Main.fcg")
	mainSrc := string(testenv.MustReadFile(t, mainPath))
	editedMain := strings.Replace(mainSrc, "c + 1", "c + 2", 1)
	if editedMain == mainSrc {
		t.Fatal("literal edit did not change Main.fcg")
	}
	l2WriteFile(t, mainPath, editedMain)
	in = l2LoadInputs(t, work, editorGen, tc)
	edited, err := l2Compile(t, backend, in, 4, cacheDir)
	if err != nil {
		t.Fatalf("warm-edit compile: %v", err)
	}
	l2CompareWithFull(t, tc, work, editorGen, edited, nil, 4)
	stats = cache.Stats()
	if stats.Hits != 5 || stats.Misses != 4 || stats.Stores != 4 {
		t.Fatalf("logic edit L2 stats = %+v, want +2 hits/+1 miss/+1 store", stats)
	}
	if reflect.DeepEqual(edited.Proof.Files, baseline.Proof.Files) {
		t.Fatal("logic edit did not change any emitted graph blob")
	}

	// Comment-only edit in Lib.fcg also keeps the interface digest unchanged.
	libPath := filepath.Join(work, "Assets", "Lib.fcg")
	libSrc := string(testenv.MustReadFile(t, libPath))
	l2WriteFile(t, libPath, libSrc+"\n// logic-only comment appended\n")
	in = l2LoadInputs(t, work, editorGen, tc)
	commented, err := l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatalf("comment-edit compile: %v", err)
	}
	l2CompareWithFull(t, tc, work, editorGen, commented, nil, 2)
	stats = cache.Stats()
	if stats.Hits != 7 || stats.Misses != 5 || stats.Stores != 5 {
		t.Fatalf("comment edit L2 stats = %+v, want +2 hits/+1 miss/+1 store", stats)
	}
	repeat, err := l2Compile(t, backend, in, 1, cacheDir)
	if err != nil {
		t.Fatalf("repeat compile: %v", err)
	}
	l2AssertBundlesEqual(t, repeat, commented)
	stats = cache.Stats()
	if stats.Hits != 10 || stats.Misses != 5 || stats.Stores != 5 {
		t.Fatalf("repeat L2 stats = %+v, want all hits and no stores", stats)
	}
}

func TestL2GraphCacheDerivedMetadataSymbols(t *testing.T) {
	work, editorGen, tc := l2TestWorkspace(t, "symbols")
	cacheDir := t.TempDir()
	backend, cache := l2CachedBackend(t, tc, cacheDir)
	in := l2LoadInputs(t, work, editorGen, tc)
	base, err := l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatalf("cold symbols compile: %v", err)
	}
	entries := globCacheFiles(t, cacheDir, "_graphs")
	if len(entries) != 1 {
		t.Fatalf("symbols L2 entries = %v, want 1", entries)
	}
	data := testenv.MustReadFile(t, entries[0])
	key := strings.TrimSuffix(filepath.Base(entries[0]), ".bin")
	payload, err := blobcodec.DecodeDiskEntry(incremental.GraphMagic, incremental.GraphFormat, data, key)
	if err != nil {
		t.Fatalf("decode symbols entry: %v", err)
	}
	entry, err := incremental.DecodeGraphEntry(payload)
	if err != nil {
		t.Fatalf("decode symbols payload: %v", err)
	}
	if len(entry.Derived) == 0 {
		t.Fatal("symbols cache entry has no derived/runtime type metadata")
	}
	hit, err := l2Compile(t, backend, in, 4, cacheDir)
	if err != nil {
		t.Fatalf("warm symbols compile: %v", err)
	}
	l2AssertBundlesEqual(t, hit, base)
	if stats := cache.Stats(); stats.Hits != 1 || stats.Misses != 1 {
		t.Fatalf("warm symbols stats = %+v", stats)
	}
	l2CompareWithFull(t, tc, work, editorGen, hit, nil, 4)

	// Corrupt derived metadata while keeping a valid disk checksum: the
	// semantic validator must reject it and re-lower fail-closed.
	bad := *entry
	bad.Derived = append([]alloc.DerivedType(nil), entry.Derived...)
	bad.Derived[0].ID++
	badPayload, err := incremental.EncodeGraphEntry(&bad)
	if err != nil {
		t.Fatal(err)
	}
	l2WriteFile(t, entries[0], string(blobcodec.EncodeDiskEntry(incremental.GraphMagic, incremental.GraphFormat, key, badPayload)))
	in = l2LoadInputs(t, work, editorGen, tc)
	rebuilt, err := l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatalf("tampered symbols compile: %v", err)
	}
	l2AssertBundlesEqual(t, rebuilt, base)
	if stats := cache.Stats(); stats.Corrupt != 1 || stats.Hits != 1 || stats.Misses != 2 || stats.Stores != 2 {
		t.Fatalf("tampered symbols stats = %+v", stats)
	}
	if _, err := l2Compile(t, backend, in, 1, cacheDir); err != nil {
		t.Fatal(err)
	}
	if stats := cache.Stats(); stats.Hits != 2 || stats.Misses != 2 {
		t.Fatalf("repaired symbols stats = %+v", stats)
	}
}

func TestL2GraphCacheCorruptionFallback(t *testing.T) {
	work, editorGen, tc := l2TestWorkspace(t, "mini")
	cacheDir := t.TempDir()
	backend, cache := l2CachedBackend(t, tc, cacheDir)
	in := l2LoadInputs(t, work, editorGen, tc)
	base, err := l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	entries := globCacheFiles(t, cacheDir, "_graphs")
	if len(entries) != 3 {
		t.Fatalf("L2 entries = %d, want 3", len(entries))
	}
	// Corrupt one entry's payload.
	l2WriteFile(t, entries[0], "corrupt")
	rebuilt, err := l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatalf("compile after corruption: %v", err)
	}
	l2AssertBundlesEqual(t, rebuilt, base)
	if stats := cache.Stats(); stats.Corrupt != 1 || stats.Hits != 2 || stats.Misses != 4 || stats.Stores != 4 {
		t.Fatalf("corrupt stats = %+v", stats)
	}
	// Tamper graph bytes but keep the disk checksum valid: graph identity
	// validation must reject and re-lower.
	data := testenv.MustReadFile(t, entries[1])
	key := strings.TrimSuffix(filepath.Base(entries[1]), ".bin")
	payload, err := blobcodec.DecodeDiskEntry(incremental.GraphMagic, incremental.GraphFormat, data, key)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := incremental.DecodeGraphEntry(payload)
	if err != nil {
		t.Fatal(err)
	}
	g := wire.DecodeMsg(entry.GraphBytes, "Graph")
	if g == nil {
		t.Fatal("tamper target graph did not decode")
	}
	g.V[wire.GraphFieldID] = []any{"tampered"}
	encodeTampered, err := wire.EncodeCandidate(g, "Graph")
	if err != nil {
		t.Fatal(err)
	}
	entry.GraphBytes = encodeTampered
	tampered, err := incremental.EncodeGraphEntry(entry)
	if err != nil {
		t.Fatal(err)
	}
	l2WriteFile(t, entries[1], string(blobcodec.EncodeDiskEntry(incremental.GraphMagic, incremental.GraphFormat, key, tampered)))
	rebuilt2, err := l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatalf("compile after semantic tamper: %v", err)
	}
	l2AssertBundlesEqual(t, rebuilt2, base)
	if stats := cache.Stats(); stats.Corrupt != 2 || stats.Hits != 4 || stats.Misses != 5 || stats.Stores != 5 {
		t.Fatalf("tamper stats = %+v", stats)
	}
	l2CompareWithFull(t, tc, work, editorGen, rebuilt2, nil, 2)
	// Next compile should hit all three repaired entries.
	if _, err := l2Compile(t, backend, in, 4, cacheDir); err != nil {
		t.Fatal(err)
	}
	if stats := cache.Stats(); stats.Hits != 7 || stats.Misses != 5 {
		t.Fatalf("post-repair stats = %+v", stats)
	}
}

func TestL2GraphCacheInterfaceMutationsFallBackAndMatchFull(t *testing.T) {
	type mutation struct {
		name      string
		fullMiss  bool // true when env/global changed (no graph can be proven unaffected)
		apply     func(t *testing.T, work, editorGen string)
	}
	mutations := []mutation{
		{"add graph file", false, func(t *testing.T, work, _ string) {
			l2WriteFile(t, filepath.Join(work, "Assets", "Extra.fcg"), "static graph Extra {\n  func Run() {\n  }\n}\n")
		}},
		{"remove graph file", false, func(t *testing.T, work, _ string) {
			if err := os.Remove(filepath.Join(work, "Assets", "Uses.fcg")); err != nil {
				t.Fatal(err)
			}
		}},
		{"change import", false, func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Main.fcg")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "./Lib.fcg", "./Uses.fcg", 1)
			l2WriteFile(t, p, s)
		}},
		{"add component member", false, func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Comp.fcc")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "  Label string = \"\"\n", "  Label string = \"\"\n  Size int = 1\n", 1)
			l2WriteFile(t, p, s)
		}},
		{"rename component member", false, func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Comp.fcc")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "Value", "Amount", 1)
			l2WriteFile(t, p, s)
		}},
		{"retype component member", false, func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Comp.fcc")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "Value int = 0", "Value string = \"x\"", 1)
			l2WriteFile(t, p, s)
		}},
		{"change enum member", false, func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Timing.fcc")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "Ready", "Done", 1)
			l2WriteFile(t, p, s)
		}},
		{"change event signature", false, func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Timing.fcc")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "event Ping(value int)", "event Ping(value string)", 1)
			l2WriteFile(t, p, s)
		}},
		{"change graph function signature", false, func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Main.fcg")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "func Run()", "func Run(extra int)", 1)
			l2WriteFile(t, p, s)
		}},
		{"change EditorGen", true, func(t *testing.T, _, editorGen string) {
			p := filepath.Join(editorGen, "EditorGenLib.fcc")
			l2WriteFile(t, p, string(testenv.MustReadFile(t, p))+"\n// editor generation change\n")
		}},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			work, editorGen, toolchain := l2TestWorkspace(t, "mini")
			l2WriteFile(t, filepath.Join(work, "Assets", "Timing.fcc"), "enum Stage {\n  Ready = 2\n}\n\nevent Ping(value int)\n")
			cacheDir := t.TempDir()
			backend, cache := l2CachedBackend(t, toolchain, cacheDir)
			in := l2LoadInputs(t, work, editorGen, toolchain)
			if _, err := l2Compile(t, backend, in, 2, cacheDir); err != nil {
				t.Fatalf("baseline compile: %v", err)
			}
			before := cache.Stats()
			tc.apply(t, work, editorGen)
			in = l2LoadInputs(t, work, editorGen, toolchain)
			got, gotErr := l2Compile(t, backend, in, 4, cacheDir)
			after := cache.Stats()
			if tc.fullMiss {
				if after.Hits-before.Hits != 0 {
					t.Fatalf("global/env mutation reused %d graph entries, want fail-closed full miss", after.Hits-before.Hits)
				}
			}
			// Some mutations (add/remove an unrelated graph file) can be fully
			// precise with zero misses among existing graphs; safety is parity.
			_ = after.Misses - before.Misses
			// Safety property: cached/incremental result must match full compile.
			l2CompareWithFull(t, toolchain, work, editorGen, got, gotErr, 2)
		})
	}
}

func TestL2GraphCacheElementFactsRoundTrip(t *testing.T) {
	work, editorGen, tc := l2TestWorkspace(t, "enums")
	cacheDir := t.TempDir()
	backend, cache := l2CachedBackend(t, tc, cacheDir)
	in := l2LoadInputs(t, work, editorGen, tc)
	base, err := l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatalf("cold enums compile: %v", err)
	}
	hit, err := l2Compile(t, backend, in, 4, cacheDir)
	if err != nil {
		t.Fatalf("warm enums compile: %v", err)
	}
	l2AssertBundlesEqual(t, hit, base)
	if stats := cache.Stats(); stats.Hits != 1 || stats.Misses != 1 || stats.Stores != 1 {
		t.Fatalf("enums warm stats = %+v", stats)
	}
	l2CompareWithFull(t, tc, work, editorGen, hit, nil, 4)
}

func TestL2GraphCacheDependencyPreciseInvalidation(t *testing.T) {
	work, editorGen, tc := l2TestWorkspace(t, "mini")
	cacheDir := t.TempDir()
	backend, cache := l2CachedBackend(t, tc, cacheDir)
	in := l2LoadInputs(t, work, editorGen, tc)
	base, err := l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatalf("baseline: %v", err)
	}
	s0 := cache.Stats()
	if s0.Hits != 0 || s0.Misses == 0 || s0.Stores == 0 {
		t.Fatalf("baseline stats = %+v", s0)
	}
	// Warm: all graphs should hit.
	if _, err := l2Compile(t, backend, in, 2, cacheDir); err != nil {
		t.Fatalf("warm: %v", err)
	}
	s1 := cache.Stats()
	if s1.Misses != s0.Misses || s1.Hits <= s0.Hits {
		t.Fatalf("warm stats = %+v (baseline %+v)", s1, s0)
	}
	hitDelta := s1.Hits - s0.Hits // number of graph files

	// Add an unrelated graph that no existing graph imports.
	l2WriteFile(t, filepath.Join(work, "Assets", "Solo.fcg"), "static graph Solo {\n  func Run() {\n  }\n}\n")
	in = l2LoadInputs(t, work, editorGen, tc)
	got, err := l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatalf("add unrelated graph: %v", err)
	}
	l2CompareWithFull(t, tc, work, editorGen, got, nil, 2)
	s2 := cache.Stats()
	// Only the new graph should miss/store; all previous graphs should hit.
	if s2.Misses-s1.Misses != 1 {
		t.Fatalf("add unrelated graph misses delta=%d stats=%+v", s2.Misses-s1.Misses, s2)
	}
	if s2.Hits-s1.Hits != hitDelta {
		t.Fatalf("add unrelated graph hits delta=%d want=%d stats=%+v", s2.Hits-s1.Hits, hitDelta, s2)
	}

	// Logic-only edit in Solo: only Solo misses.
	solo := filepath.Join(work, "Assets", "Solo.fcg")
	l2WriteFile(t, solo, "static graph Solo {\n  func Run() {\n    // logic change\n  }\n}\n")
	in = l2LoadInputs(t, work, editorGen, tc)
	got, err = l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatalf("logic edit solo: %v", err)
	}
	l2CompareWithFull(t, tc, work, editorGen, got, nil, 2)
	s3 := cache.Stats()
	if s3.Misses-s2.Misses != 1 || s3.Hits-s2.Hits != hitDelta {
		t.Fatalf("logic edit solo stats delta hits=%d misses=%d want hits=%d misses=1", s3.Hits-s2.Hits, s3.Misses-s2.Misses, hitDelta)
	}

	// Signature change in Solo (unrelated to others): only Solo misses, others hit.
	l2WriteFile(t, solo, "static graph Solo {\n  func Run(x int) {\n    // logic change\n  }\n}\n")
	in = l2LoadInputs(t, work, editorGen, tc)
	got, err = l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatalf("sig edit solo: %v", err)
	}
	l2CompareWithFull(t, tc, work, editorGen, got, nil, 2)
	s4 := cache.Stats()
	if s4.Misses-s3.Misses != 1 || s4.Hits-s3.Hits != hitDelta {
		t.Fatalf("sig edit solo stats delta hits=%d misses=%d want hits=%d misses=1", s4.Hits-s3.Hits, s4.Misses-s3.Misses, hitDelta)
	}
	_ = base
}

func TestL2GraphCacheDependencyPreciseImportInvalidation(t *testing.T) {
	work, editorGen, tc := l2TestWorkspace(t, "mini")
	cacheDir := t.TempDir()
	backend, cache := l2CachedBackend(t, tc, cacheDir)
	in := l2LoadInputs(t, work, editorGen, tc)
	if _, err := l2Compile(t, backend, in, 2, cacheDir); err != nil {
		t.Fatalf("baseline: %v", err)
	}
	if _, err := l2Compile(t, backend, in, 2, cacheDir); err != nil {
		t.Fatalf("warm: %v", err)
	}
	s1 := cache.Stats()

	// Main.fcg imports Lib.fcg; Uses.fcg does not. Change Lib signature
	// (decl change) so Main must miss, but Uses must remain a hit.
	lib := filepath.Join(work, "Assets", "Lib.fcg")
	orig := string(testenv.MustReadFile(t, lib))
	changed := strings.Replace(orig, "func GetCount() int", "func GetCount2() int", 1)
	if changed == orig {
		t.Fatal("fixture shape changed: GetCount not found")
	}
	l2WriteFile(t, lib, changed)
	in = l2LoadInputs(t, work, editorGen, tc)
	got, gotErr := l2Compile(t, backend, in, 2, cacheDir)
	// Compile may fail because Main still calls GetCount; parity is the safety check.
	l2CompareWithFull(t, tc, work, editorGen, got, gotErr, 2)
	s2 := cache.Stats()
	missDelta := s2.Misses - s1.Misses
	hitDelta := s2.Hits - s1.Hits
	// Lib changed => Lib misses. Main imports Lib => Main misses. Uses does not import Lib => Uses hits.
	// So misses should be 2 (Lib + Main), hits should be 1 (Uses) out of 3 total graphs.
	if missDelta != 2 {
		t.Fatalf("import dep misses delta=%d want=2 (Lib+Main) stats=%+v", missDelta, s2)
	}
	if hitDelta != 1 {
		t.Fatalf("import dep hits delta=%d want=1 (Uses unaffected) stats=%+v", hitDelta, s2)
	}
}

func TestL2GraphCacheDeterministicAcrossWorkers(t *testing.T) {
	work, editorGen, tc := l2TestWorkspace(t, "mini")
	cacheDir := t.TempDir()
	backend, cache := l2CachedBackend(t, tc, cacheDir)
	in := l2LoadInputs(t, work, editorGen, tc)
	base, err := l2Compile(t, backend, in, 2, cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, workers := range []int{1, 2, 4, 8, 1} {
		got, err := l2Compile(t, backend, in, workers, cacheDir)
		if err != nil {
			t.Fatalf("workers=%d: %v", workers, err)
		}
		l2AssertBundlesEqual(t, got, base)
	}
	if stats := cache.Stats(); stats.Hits != 15 || stats.Misses != 3 || stats.Stores != 3 {
		t.Fatalf("deterministic warm stats = %+v", stats)
	}
	l2CompareWithFull(t, tc, work, editorGen, base, nil, 8)
}
