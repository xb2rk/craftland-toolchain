package compiler

import (
	"context"
	"sync"

	"craftland/compiler/internal/blobcodec"
	"craftland/compiler/internal/loader"
)

// builtinCacheKey pins the parsed toolchain library index to the exact
// content hashes already recorded in PreparedInputs. Identical content
// at different installation paths parses once per process.
type builtinCacheKey struct {
	compilerHash  string
	librariesHash string
	mirrorHash    string
}

type builtinCacheEntry struct {
	once   sync.Once
	symbol *loader.BuiltinSymbol
	err    error
}

var builtinIndexCache sync.Map // builtinCacheKey -> *builtinCacheEntry

// loadBuiltinIndex returns the immutable builtin symbol/library index for
// one toolchain. The first caller parses BuiltinSymbol.json and the
// shipped .fcc libraries; subsequent compiles reuse the same value.
func loadBuiltinIndex(toolchainDir string, key builtinCacheKey) (*loader.BuiltinSymbol, error) {
	return loadBuiltinIndexWithDisk(toolchainDir, key, nil)
}

func loadBuiltinIndexWithDisk(toolchainDir string, key builtinCacheKey, disk *blobcodec.DiskCache) (*loader.BuiltinSymbol, error) {
	actual, _ := builtinIndexCache.LoadOrStore(key, &builtinCacheEntry{})
	entry := actual.(*builtinCacheEntry)
	entry.once.Do(func() {
		bs, err := loadBuiltinIndexFromDisk(toolchainDir, key, disk)
		if err != nil {
			entry.err = err
			return
		}
		entry.symbol = bs
	})
	return entry.symbol, entry.err
}

// loadBuiltinIndexContext checks cancellation around the shared parse.
// The cache stores only completed immutable results, never a canceled
// partial parse.
func loadBuiltinIndexContext(ctx context.Context, toolchainDir string, key builtinCacheKey, disk *blobcodec.DiskCache) (*loader.BuiltinSymbol, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bs, err := loadBuiltinIndexWithDisk(toolchainDir, key, disk)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return bs, nil
}
