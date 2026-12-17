package generation

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// Reviewed toolchains are data. A matching executable alone is insufficient:
// the compiler loads the sibling .fcc tree before compiling the project.
// Review data itself lives in the dialect package; this package pins a
// generation context from an explicit reviewed profile list.

type Toolchain struct{ Compiler, Libraries, Mirror string }
type Compatibility struct {
	Toolchain                Toolchain
	Version, Schema, Adapter string
	Floor                    uint64
	Roles                    map[string]OperandRole
}
type OperandRole struct {
	Space    string
	Position int
}
type Record struct {
	ID, Parent, Input, Profile, Registry, Stable, Volatile, Manifest string
	Seed, EffectiveSeed                                              uint64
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

// One wrapper process serves one compiler invocation. Pin one immutable
// context before starting any shard. Never overwrite a running generation.
var ProcessGeneration atomic.Pointer[Context]

// Current returns the pinned process generation, or nil when unset.
func Current() *Context { return ProcessGeneration.Load() }

const RegistryFile = "registry.json"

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
	return tc, raw, data, nil
}

// NewGenerationFromProfiles pins a local consumer's explicitly reviewed
// profiles alongside the exact toolchain and EditorGen input. The wrapper
// continues to use only its embedded production profiles.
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
	return &Context{Exe: exe, Profile: *matched, ProfileHash: JsonDigest(matched), Registry: r, Encoded: encoded, RegistryHash: DigestBytes(encoded), Symbol: s}, nil
}
func (c *Context) Compatible(eg string) bool {
	s, err := ReadIdentity(eg)
	return err == nil && s.Seed == c.Symbol.Seed && s.Stable == c.Symbol.Stable
}
func (c *Context) Unchanged() bool {
	tc, _, _, err := ReadToolchain(c.Exe)
	return err == nil && c.Profile.Toolchain == tc
}
func (c *Context) Input(key string) string {
	return JsonDigest([]any{key, c.ProfileHash, c.RegistryHash, c.Symbol.Seed, c.Symbol.Stable})
}

// CompatibleSnapshot reports whether the snapshot generation record g
// (Meta.Generation) still matches the pinned process generation and
// the on-disk registry.json/ScriptManifest.json hashes in dir. The
// Meta-level stale-merge-binding check stays with the wrapper caller
// (Meta is a wrapper store type); the wrapper shim passes
// m.Generation, m.Key, m.CompilerHash, and m.GenerationToken here.
func CompatibleSnapshot(dir string, g *Record, key, compilerHash, generationToken string) bool {
	c := ProcessGeneration.Load()
	if c == nil {
		return g == nil
	}
	if g == nil || g.ID == "" || g.Input != key || g.Profile != c.ProfileHash || g.Registry != c.RegistryHash || compilerHash != c.Profile.Toolchain.Compiler || g.Seed != c.Symbol.Seed || g.EffectiveSeed != max(g.Seed, c.Profile.Floor) || g.Stable != c.Symbol.Stable || g.Volatile != generationToken {
		return false
	}
	s, err := ReadIdentity(filepath.Join(dir, editorGenDirName))
	if err != nil || s != (SymbolIdentity{g.Seed, g.Stable, g.Volatile}) {
		return false
	}
	for path, want := range map[string]string{RegistryFile: g.Registry, filepath.Join(compiledDirName, ScriptManifestName): g.Manifest} {
		if h, err := HashFileHex(filepath.Join(dir, path)); err != nil || h != want {
			return false
		}
	}
	return true
}

const (
	editorGenDirName = "editorGen"
	compiledDirName  = "compiled"
)
