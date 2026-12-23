package generation

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Reviewed toolchains are data. A matching executable alone is insufficient:
// the compiler loads the sibling .fcc tree before compiling the project.
// Review data itself lives in the dialect package; this package pins a
// generation context from an explicit reviewed profile list.

type Toolchain struct{ Compiler, Libraries, Mirror, MetaTypeMap string }
type Compatibility struct {
	Toolchain                Toolchain
	Version, Schema, Adapter string
	Floor                    uint64
	Roles                    map[string]OperandRole
	// Opcodes carries the descriptor's opcode table at runtime. It is
	// excluded from JSON hashing: profile identity is defined by the
	// toolchain/schema fields above, and opcode values are pinned by
	// the dialect descriptor's own validation instead.
	Opcodes map[string]uint64 `json:"-"`
}
type OperandRole struct {
	Space    string
	Position int
}

type Context struct {
	Exe          string
	Profile      Compatibility
	ProfileHash  string
	Registry     Registry
	Encoded      []byte
	RegistryHash string
	Symbol       SymbolIdentity
}
type SymbolIdentity struct {
	Seed             uint64
	Stable, Volatile string
}

func DigestBytes(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func JsonDigest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return DigestBytes(b)
}

func ReadIdentity(eg string) (SymbolIdentity, error) {
	b, err := os.ReadFile(filepath.Join(eg, EditorGenSymbolName))
	if err != nil {
		return SymbolIdentity{}, err
	}
	var doc struct{ NameSpace struct{ UIDSeed *uint64 } }
	if json.Unmarshal(b, &doc) != nil || doc.NameSpace.UIDSeed == nil || *doc.NameSpace.UIDSeed > 1<<53-1 {
		return SymbolIdentity{}, fmt.Errorf("invalid_uid_seed")
	}
	s, v := SymbolFingerprintParts(b)
	if !SymbolPartsParseable(s, v) {
		return SymbolIdentity{}, fmt.Errorf("invalid_symbol")
	}
	return SymbolIdentity{*doc.NameSpace.UIDSeed, s, v}, nil
}

func ReadToolchain(exe string) (Toolchain, map[string][]byte, []byte, error) {
	var tc Toolchain
	hash, err := HashFileHex(exe)
	if err != nil {
		return tc, nil, nil, err
	}
	tc.Compiler = hash
	root := filepath.Dir(exe)
	raw := map[string][]byte{}
	hashes := map[string]string{}
	err = filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() || !strings.EqualFold(filepath.Ext(path), ".fcc") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		raw[name] = b
		hashes[name] = DigestBytes(b)
		return nil
	})
	if err != nil {
		return tc, nil, nil, err
	}
	tc.Libraries = JsonDigest(hashes)
	data, err := os.ReadFile(filepath.Join(root, "BuiltinSymbol.json"))
	if err != nil {
		return tc, nil, nil, err
	}
	tc.Mirror = DigestBytes(data)
	if meta, err := os.ReadFile(filepath.Join(root, "UGCMetaTypeMap.bytes")); err == nil {
		tc.MetaTypeMap = DigestBytes(meta)
	} else if !os.IsNotExist(err) {
		return tc, nil, nil, err
	}
	return tc, raw, data, nil
}

type pinCacheKey struct {
	exe         string
	toolchain   Toolchain
	profileHash string
	symbol      SymbolIdentity
}

// The generation context is immutable once pinned. Reusing it for identical
// toolchain/profile/EditorGen content avoids re-harvesting declarations in
// the same process, while the caller still re-reads and hashes the input
// files around Verify to detect drift fail-closed.
var pinCache sync.Map // pinCacheKey -> *Context

// NewGenerationFromProfiles pins a consumer's explicitly reviewed profiles
// alongside the exact toolchain and EditorGen input.
func NewGenerationFromProfiles(exe, eg string, profiles []Compatibility) (*Context, error) {
	tc, files, b, err := ReadToolchain(exe)
	if err != nil {
		return nil, fmt.Errorf("toolchain_unreadable: %w", err)
	}
	var matched *Compatibility
	for i := range profiles {
		if profiles[i].Toolchain == tc {
			if matched != nil {
				return nil, fmt.Errorf("ambiguous_profile")
			}
			matched = &profiles[i]
		}
	}
	if matched == nil || matched.Adapter != "fcc-v1" || matched.Schema == "" || matched.Floor == 0 {
		return nil, fmt.Errorf("unreviewed_toolchain")
	}
	s, err := ReadIdentity(eg)
	if err != nil {
		return nil, err
	}
	profileHash := JsonDigest(matched)
	key := pinCacheKey{exe: exe, toolchain: tc, profileHash: profileHash, symbol: s}
	if cached, ok := pinCache.Load(key); ok {
		return cached.(*Context), nil
	}
	r, err := HarvestRegistry(files, b, *matched)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(struct {
		Profile  Compatibility
		Registry Registry
	}{*matched, r})
	if err != nil {
		return nil, err
	}
	ctx := &Context{Exe: exe, Profile: *matched, ProfileHash: profileHash, Registry: r, Encoded: encoded, RegistryHash: DigestBytes(encoded), Symbol: s}
	if cached, loaded := pinCache.LoadOrStore(key, ctx); loaded {
		return cached.(*Context), nil
	}
	return ctx, nil
}
