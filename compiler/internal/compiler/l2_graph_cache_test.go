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
	return backend.Compile(context.Background(), in, contract.CompileOptions{Workers: workers, ParseCacheDir: cacheDir})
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
		name  string
		apply func(t *testing.T, work, editorGen string)
	}
	mutations := []mutation{
		{"add graph file", func(t *testing.T, work, _ string) {
			l2WriteFile(t, filepath.Join(work, "Assets", "Extra.fcg"), "static graph Extra {\n  func Run() {\n  }\n}\n")
		}},
		{"remove graph file", func(t *testing.T, work, _ string) {
			if err := os.Remove(filepath.Join(work, "Assets", "Uses.fcg")); err != nil {
				t.Fatal(err)
			}
		}},
		{"change import", func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Main.fcg")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "./Lib.fcg", "./Uses.fcg", 1)
			l2WriteFile(t, p, s)
		}},
		{"add component member", func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Comp.fcc")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "  Label string = \"\"\n", "  Label string = \"\"\n  Size int = 1\n", 1)
			l2WriteFile(t, p, s)
		}},
		{"rename component member", func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Comp.fcc")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "Value", "Amount", 1)
			l2WriteFile(t, p, s)
		}},
		{"retype component member", func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Comp.fcc")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "Value int = 0", "Value string = \"x\"", 1)
			l2WriteFile(t, p, s)
		}},
		{"change enum member", func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Timing.fcc")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "Ready", "Done", 1)
			l2WriteFile(t, p, s)
		}},
		{"change event signature", func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Timing.fcc")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "event Ping(value int)", "event Ping(value string)", 1)
			l2WriteFile(t, p, s)
		}},
		{"change graph function signature", func(t *testing.T, work, _ string) {
			p := filepath.Join(work, "Assets", "Main.fcg")
			s := strings.Replace(string(testenv.MustReadFile(t, p)), "func Run()", "func Run(extra int)", 1)
			l2WriteFile(t, p, s)
		}},
		{"change EditorGen", func(t *testing.T, _, editorGen string) {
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
			if after.Hits-before.Hits != 0 {
				t.Fatalf("interface mutation reused %d graph entries, want fail-closed full miss", after.Hits-before.Hits)
			}
			if after.Misses-before.Misses == 0 {
				t.Fatal("interface mutation was not counted as an L2 miss")
			}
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
