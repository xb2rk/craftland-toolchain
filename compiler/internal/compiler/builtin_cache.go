package compiler

import (
	"path/filepath"
	"sync"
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
	symbol *builtinSymbol
	err    error
}

var builtinIndexCache sync.Map // builtinCacheKey -> *builtinCacheEntry

// loadBuiltinIndex returns the immutable builtin symbol/library index for
// one toolchain. The first caller parses BuiltinSymbol.json and the
// shipped .fcc libraries; subsequent compiles reuse the same value.
func loadBuiltinIndex(toolchainDir string, key builtinCacheKey) (*builtinSymbol, error) {
	actual, _ := builtinIndexCache.LoadOrStore(key, &builtinCacheEntry{})
	entry := actual.(*builtinCacheEntry)
	entry.once.Do(func() {
		bs, err := loadBuiltinSymbol(filepath.Join(toolchainDir, "BuiltinSymbol.json"))
		if err == nil {
			err = loadCallables(toolchainDir, bs)
		}
		if err != nil {
			entry.err = err
			return
		}
		entry.symbol = bs
	})
	return entry.symbol, entry.err
}
