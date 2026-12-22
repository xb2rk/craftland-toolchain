package compiler

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/blobcodec"
	"craftland/compiler/internal/incremental"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/testenv"
)

func globCacheFiles(t *testing.T, cacheDir, sub string) []string {
	t.Helper()
	root := filepath.Join(cacheDir, sub)
	if _, err := os.Stat(root); err != nil {
		return nil
	}
	var out []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && filepath.Ext(path) == ".bin" {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestBuiltinDiskCacheRoundTripCorruptAndKeyInvalidation(t *testing.T) {
	root := hermeticRepoRoot(t)
	tc, err := testenv.NewToolchain(root)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := parseBuiltinIndex(tc.Dir)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := loader.EncodeBuiltinSymbol(fresh)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := loader.DecodeBuiltinSymbol(payload)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fresh, decoded) {
		t.Fatal("builtin disk codec changed the parsed toolchain index")
	}

	key := builtinCacheKey{compilerHash: "c1", librariesHash: "l1", mirrorHash: "m1"}
	cacheRoot := t.TempDir()
	disk := incremental.OpenParseCache(cacheRoot).Sub("_builtin")
	first, err := loadBuiltinIndexFromDisk(tc.Dir, key, disk)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, fresh) {
		t.Fatal("cold disk load differs from direct parse")
	}
	dk := builtinDiskKey(key)
	if data, err := disk.Get(dk); err != nil || len(data) == 0 {
		t.Fatalf("cold load did not populate cache: len=%d err=%v", len(data), err)
	}
	second, err := loadBuiltinIndexFromDisk(tc.Dir, key, disk)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(second, fresh) {
		t.Fatal("warm disk load differs from direct parse")
	}

	// Corrupt entry is removed and rebuilt from the pinned toolchain.
	if err := os.WriteFile(disk.Path(dk), []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	rebuilt, err := loadBuiltinIndexFromDisk(tc.Dir, key, disk)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rebuilt, fresh) {
		t.Fatal("corrupt cache rebuild differs from direct parse")
	}
	data, err := disk.Get(dk)
	if err != nil {
		t.Fatalf("rebuilt cache entry missing: %v", err)
	}
	gotPayload, err := blobcodec.DecodeDiskEntry(builtinDiskMagic, builtinDiskFormat, data, dk)
	if err != nil {
		t.Fatalf("rebuilt cache entry invalid: %v", err)
	}
	roundTrip, err := loader.DecodeBuiltinSymbol(gotPayload)
	if err != nil || !reflect.DeepEqual(roundTrip, fresh) {
		t.Fatalf("rebuilt cache decode differs: %v", err)
	}

	// A different toolchain identity never serves the old entry.
	otherKey := key
	otherKey.mirrorHash = "m2"
	if builtinDiskKey(otherKey) == dk {
		t.Fatal("cache key ignored mirror hash")
	}
	if _, err := loadBuiltinIndexFromDisk(tc.Dir, otherKey, disk); err != nil {
		t.Fatal(err)
	}
	if _, err := disk.Get(builtinDiskKey(otherKey)); err != nil {
		t.Fatalf("new toolchain key not cached: %v", err)
	}
}

func TestEditorGenDiskCacheRoundTripCorruptAndTamper(t *testing.T) {
	root, tc, editorGen := hermeticEnv(t)
	in, genCtx, err := testenv.Load(root, "mini", editorGen, tc)
	if err != nil {
		t.Fatal(err)
	}
	contract := loader.EmitterContract{TupleAssembly: true, EnforcePlatform: true, IndexedUpdate: true}
	salt := loader.EditorGenKeySalt(in.EditorGenFiles)
	disk := incremental.OpenParseCache(t.TempDir()).Sub("_editorgen")
	cold, err := loader.LoadEditorSnapshot(genCtx, contract, editorGen, disk, salt)
	if err != nil {
		t.Fatal(err)
	}
	key := loader.EditorDiskKey(genCtx, contract, salt)
	if _, err := disk.Get(key); err != nil {
		t.Fatalf("cold EditorGen load did not populate cache: %v", err)
	}
	warm, err := loader.LoadEditorSnapshot(genCtx, contract, editorGen, disk, salt)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cold, warm) {
		t.Fatal("warm EditorGen disk load differs from cold parse")
	}

	// Corrupt entry is removed and rebuilt.
	if err := os.WriteFile(disk.Path(key), []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	rebuilt, err := loader.LoadEditorSnapshot(genCtx, contract, editorGen, disk, salt)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rebuilt, cold) {
		t.Fatal("corrupt EditorGen rebuild differs from cold parse")
	}

	// Even with a stale key salt, changed EditorGen files are re-verified
	// before a cached snapshot is served.
	if err := os.WriteFile(filepath.Join(editorGen, loader.EditorGenLibrary), []byte("// changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := loader.LoadEditorSnapshot(genCtx, contract, editorGen, disk, salt)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Files[loader.EditorGenLibrary] == cold.Files[loader.EditorGenLibrary] {
		t.Fatal("changed EditorGen library served stale cached snapshot")
	}

	// A changed salt or contract selects a distinct cache key.
	if loader.EditorDiskKey(genCtx, contract, salt+"x") == key {
		t.Fatal("cache key ignored EditorGen file identity")
	}
	otherContract := contract
	otherContract.EnforcePlatform = false
	if loader.EditorDiskKey(genCtx, otherContract, salt) == key {
		t.Fatal("cache key ignored emitter contract")
	}
}

func TestGenerationContextReusedWithinProcess(t *testing.T) {
	root, tc, editorGen := hermeticEnv(t)
	_, c1, err := testenv.Load(root, "mini", editorGen, tc)
	if err != nil {
		t.Fatal(err)
	}
	_, c2, err := testenv.Load(root, "mini", editorGen, tc)
	if err != nil {
		t.Fatal(err)
	}
	if c1 != c2 {
		t.Fatal("identical toolchain/EditorGen content was re-harvested instead of reusing the generation context")
	}
}

func TestHermeticCompileWithDiskCachesAndCorruption(t *testing.T) {
	in, tc := hermeticFixture(t, "mini")
	cacheDir := t.TempDir()
	opts := contract.CompileOptions{Workers: 2, ParseCacheDir: cacheDir}
	backend := NewBackendWithRegistry(tc.Registry)
	first, err := backend.Compile(context.Background(), in, opts)
	if err != nil {
		t.Fatalf("first compile: %v", err)
	}
	if len(globCacheFiles(t, cacheDir, "_builtin")) == 0 || len(globCacheFiles(t, cacheDir, "_editorgen")) == 0 {
		t.Fatal("compile did not populate toolchain/EditorGen disk caches")
	}
	// Corrupt every non-parse cache entry; the next compile must rebuild it
	// fail-closed and produce the same bundle.
	for _, dir := range []string{"_builtin", "_editorgen"} {
		for _, path := range globCacheFiles(t, cacheDir, dir) {
			if err := os.WriteFile(path, []byte{0, 1, 2, 3}, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	second, err := backend.Compile(context.Background(), in, opts)
	if err != nil {
		t.Fatalf("compile after cache corruption: %v", err)
	}
	if first.Identity != second.Identity || !reflect.DeepEqual(first.Proof, second.Proof) {
		t.Fatal("cache corruption changed bundle identity/proof")
	}
	for name, data := range first.Files {
		if !bytes.Equal(second.Files[name], data) {
			t.Fatalf("cache corruption changed %s", name)
		}
	}
}
