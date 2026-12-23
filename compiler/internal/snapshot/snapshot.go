// Package snapshot turns a project directory plus pinned toolchain and
// EditorGen directories into the immutable contract.PreparedInputs used
// by the compiler backend. It never spawns the stock compiler.
package snapshot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"craftland/compiler/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/parallel"
	"craftland/compiler/internal/source"
)

// LoadOptions locates the inputs of one compile and selects the build
// flags that affect output.
type LoadOptions struct {
	ProjectID    string
	Kind         contract.InvocationKind
	Root         string
	AssetsDir    string
	EditorGenDir string
	CompilerPath string
	ToolchainDir string
	Debug        bool
	Optimize     bool
	// DialectID optionally pins one reviewed dialect by ID instead of
	// accepting whichever profile matches the toolchain first.
	DialectID string
	// DialectProfilesPath optionally replaces the embedded profiles with a
	// reviewed JSON descriptor list (for alternate pinned toolchains).
	DialectProfilesPath string
	// Registry optionally replaces the embedded production dialect registry.
	// It exists so hermetic tests and alternate reviewed toolchains can be
	// pinned without mutating package state.
	Registry *dialect.Registry
}

// Load scans the project and toolchain and returns deterministic inputs.
// Every path stored in the returned value is project-relative and slash
// normalized; machine-local absolute paths remain runtime-only fields.
func Load(opts LoadOptions) (contract.PreparedInputs, error) {
	in, _, err := LoadWithContext(opts)
	return in, err
}

// LoadWithContext is Load plus the pinned generation context it already
// harvested, avoiding a second toolchain/library read in the backend.
func LoadWithContext(opts LoadOptions) (contract.PreparedInputs, *generation.Context, error) {
	return LoadWithContextContext(context.Background(), opts)
}

// LoadWithContextContext is LoadWithContext with cooperative cancellation
// while scanning snapshot files.
func LoadWithContextContext(reqCtx context.Context, opts LoadOptions) (contract.PreparedInputs, *generation.Context, error) {
	in, genCtx, _, err := LoadWithManager(reqCtx, opts)
	return in, genCtx, err
}

// LoadWithManager is LoadWithContextContext plus the source.Manager it
// read every project/EditorGen file through exactly once. The compile
// pipeline consumes the Manager's bytes directly (indexing, EditorGen
// pairing) instead of re-reading files; identity fields in the
// returned PreparedInputs are derived from those same bytes, so the
// two views cannot disagree.
func LoadWithManager(reqCtx context.Context, opts LoadOptions) (contract.PreparedInputs, *generation.Context, *source.Manager, error) {
	if err := reqCtx.Err(); err != nil {
		return contract.PreparedInputs{}, nil, nil, err
	}
	in := contract.PreparedInputs{
		ProjectID:           opts.ProjectID,
		Kind:                opts.Kind,
		Root:                opts.Root,
		AssetsDir:           opts.AssetsDir,
		EditorGenDir:        opts.EditorGenDir,
		CompilerPath:        opts.CompilerPath,
		ToolchainDir:        opts.ToolchainDir,
		Debug:               opts.Debug,
		Optimize:            opts.Optimize,
		DialectProfilesPath: opts.DialectProfilesPath,
	}
	if in.Kind == "" {
		in.Kind = contract.InvocationPreview
	}
	if in.Root == "" {
		return in, nil, nil, fmt.Errorf("snapshot: missing project root")
	}
	if in.AssetsDir == "" {
		in.AssetsDir = filepath.Join(in.Root, "Assets")
	}
	if in.CompilerPath == "" {
		return in, nil, nil, fmt.Errorf("snapshot: missing compiler path")
	}
	if in.EditorGenDir == "" {
		return in, nil, nil, fmt.Errorf("snapshot: missing EditorGen directory")
	}
	compilerDir := filepath.Dir(in.CompilerPath)
	if in.ToolchainDir == "" {
		in.ToolchainDir = compilerDir
	} else if !sameLocalPath(in.ToolchainDir, compilerDir) {
		return in, nil, nil, fmt.Errorf("snapshot: toolchain directory must be the compiler directory")
	}
	for name, dir := range map[string]string{
		"root": in.Root, "assets": in.AssetsDir, "editorGen": in.EditorGenDir, "toolchain": in.ToolchainDir,
	} {
		if _, err := os.Stat(dir); err != nil {
			return in, nil, nil, fmt.Errorf("snapshot: %s directory: %w", name, err)
		}
	}
	if _, err := os.Stat(in.CompilerPath); err != nil {
		return in, nil, nil, fmt.Errorf("snapshot: compiler binary: %w", err)
	}

	// Single read of every project/EditorGen file for this compile.
	// Everything below (identity lists, semantic digest) is derived
	// from these bytes; later pipeline stages reuse the same Manager.
	mgr, err := source.Load(reqCtx, in.AssetsDir, in.EditorGenDir)
	if err != nil {
		return in, nil, nil, fmt.Errorf("snapshot: %w", err)
	}
	var sources []contract.SourceFile
	for _, f := range mgr.AssetsFiles() {
		sources = append(sources, contract.SourceFile{Path: f.Path, SHA256: f.Digest, Size: f.Size})
	}
	var editorFiles []contract.SourceFile
	for _, f := range mgr.EditorGenFiles() {
		sf := contract.SourceFile{Path: f.Path, SHA256: f.Digest, Size: f.Size}
		if f.Path == generation.EditorGenSymbolName {
			// Registration suffix is editor-session noise; canonicalize
			// exactly as the old scanFiles normalize step did so
			// EditorGenDigest stays stable across no-op rebuilds.
			nb := generation.NormalizeSymbolBytes(f.Bytes)
			sum := sha256.Sum256(nb)
			sf.SHA256 = hex.EncodeToString(sum[:])
			sf.Size = int64(len(nb))
		}
		editorFiles = append(editorFiles, sf)
	}

	profiles, err := dialect.Profiles()
	if err != nil {
		return in, nil, nil, err
	}
	registry := opts.Registry
	if opts.DialectProfilesPath != "" {
		if registry != nil {
			return in, nil, nil, fmt.Errorf("snapshot: dialect profiles path and registry are mutually exclusive")
		}
		registry, err = dialect.LoadFile(opts.DialectProfilesPath)
		if err != nil {
			return in, nil, nil, fmt.Errorf("snapshot: dialect profiles: %w", err)
		}
	}
	if opts.DialectID != "" {
		if registry == nil {
			registry, err = dialect.DefaultRegistry()
			if err != nil {
				return in, nil, nil, err
			}
		}
		registry, err = registry.Select(opts.DialectID)
		if err != nil {
			return in, nil, nil, fmt.Errorf("snapshot: %w", err)
		}
	}
	if registry != nil {
		profiles = registry.Profiles()
	}
	ctx, err := generation.NewGenerationFromProfiles(in.CompilerPath, in.EditorGenDir, profiles)
	if err != nil {
		return in, nil, nil, fmt.Errorf("snapshot: generation: %w", err)
	}
	var d *dialect.Descriptor
	if registry != nil {
		d, err = registry.DescriptorFor(ctx.Profile)
	} else {
		d, err = dialect.DescriptorFor(ctx.Profile)
	}
	if err != nil {
		return in, nil, nil, err
	}
	if opts.DialectID != "" && d.ID != opts.DialectID {
		return in, nil, nil, fmt.Errorf("snapshot: dialect %q does not match toolchain %q", opts.DialectID, d.ID)
	}
	in.DialectID = d.ID
	in.CompilerHash = ctx.Profile.Toolchain.Compiler
	in.LibrariesHash = ctx.Profile.Toolchain.Libraries
	in.MirrorHash = ctx.Profile.Toolchain.Mirror
	in.ProfileHash = ctx.ProfileHash
	in.RegistryHash = ctx.RegistryHash
	in.EditorStable = ctx.Symbol.Stable
	in.EditorVolatile = ctx.Symbol.Volatile
	in.Seed = ctx.Symbol.Seed
	if in.Seed < d.Profile.Floor {
		in.EffectiveSeed = d.Profile.Floor
	} else {
		in.EffectiveSeed = in.Seed
	}
	in.Sources = sources
	in.EditorGenFiles = editorFiles
	sem, err := editorSemanticDigest(ctx, mgr)
	if err != nil {
		return in, nil, nil, fmt.Errorf("snapshot: editorGen semantic: %w", err)
	}
	in.EditorGenSemanticDigest = sem
	return in, ctx, mgr, nil
}

func editorSemanticDigest(ctx *generation.Context, mgr *source.Manager) (string, error) {
	sym, ok := mgr.GetEditorGen(generation.EditorGenSymbolName)
	if !ok {
		return "", fmt.Errorf("missing %s", generation.EditorGenSymbolName)
	}
	library, ok := mgr.GetEditorGen("EditorGenLib.fcc")
	if !ok {
		return "", fmt.Errorf("missing EditorGenLib.fcc")
	}
	snap, err := loader.ParseEditorSnapshotFromFiles(ctx, sym.Bytes, library.Bytes, func(name string) ([]byte, error) {
		f, ok := mgr.GetEditorGen(name)
		if !ok {
			return nil, os.ErrNotExist
		}
		return f.Bytes, nil
	})
	if err != nil {
		return "", err
	}
	return snap.SemanticDigest()
}

// Verify recomputes the snapshot from the current filesystem and rejects
// any drift from the supplied inputs. It does not compare runtime-only
// locations, so callers must pass the same locations in opts.
func Verify(in contract.PreparedInputs) error {
	_, err := VerifyWithContext(in)
	return err
}

// VerifyWithContext is Verify plus the freshly harvested generation
// context, so the backend can compile with the same pinned context.
func VerifyWithContext(in contract.PreparedInputs) (*generation.Context, error) {
	return VerifyWithContextRegistry(in, nil)
}

// VerifyWithContextRegistry is VerifyWithContext with an optional dialect
// registry, used by hermetic tests and alternate reviewed toolchains.
func VerifyWithContextRegistry(in contract.PreparedInputs, registry *dialect.Registry) (*generation.Context, error) {
	return VerifyWithContextRegistryContext(context.Background(), in, registry)
}

// VerifyWithContextRegistryContext is VerifyWithContextRegistry with
// cooperative cancellation.
func VerifyWithContextRegistryContext(ctx context.Context, in contract.PreparedInputs, registry *dialect.Registry) (*generation.Context, error) {
	opts := LoadOptions{
		ProjectID: in.ProjectID, Kind: in.Kind, Root: in.Root,
		AssetsDir: in.AssetsDir, EditorGenDir: in.EditorGenDir,
		CompilerPath: in.CompilerPath, ToolchainDir: in.ToolchainDir,
		Debug: in.Debug, Optimize: in.Optimize, Registry: registry,
		DialectID: in.DialectID,
	}
	if registry == nil {
		opts.DialectProfilesPath = in.DialectProfilesPath
	}
	fresh, ctx2, err := LoadWithContextContext(ctx, opts)
	if err != nil {
		return nil, err
	}
	if err := comparePrepared(in, fresh); err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	return ctx2, nil
}

func comparePrepared(want, got contract.PreparedInputs) error {
	if want.ProjectID != got.ProjectID || want.Kind != got.Kind {
		return fmt.Errorf("project metadata changed")
	}
	if want.DialectID != got.DialectID || want.CompilerHash != got.CompilerHash ||
		want.LibrariesHash != got.LibrariesHash || want.MirrorHash != got.MirrorHash ||
		want.ProfileHash != got.ProfileHash || want.RegistryHash != got.RegistryHash {
		return fmt.Errorf("toolchain or dialect changed")
	}
	if want.Seed != got.Seed || want.EffectiveSeed != got.EffectiveSeed ||
		want.Debug != got.Debug || want.Optimize != got.Optimize {
		return fmt.Errorf("build options changed")
	}
	if !equalFiles(want.Sources, got.Sources) {
		return fmt.Errorf("project sources changed")
	}
	// Prefer semantic editor snapshot comparison (ignores no-op Studio regen).
	if want.EditorGenSemanticDigest != "" && got.EditorGenSemanticDigest != "" {
		if want.EditorGenSemanticDigest != got.EditorGenSemanticDigest {
			return fmt.Errorf("EditorGen semantic snapshot changed")
		}
		return nil
	}
	if want.EditorStable != got.EditorStable || want.EditorVolatile != got.EditorVolatile {
		return fmt.Errorf("EditorGen symbol changed")
	}
	if !equalFiles(want.EditorGenFiles, got.EditorGenFiles) {
		return fmt.Errorf("EditorGen files changed")
	}
	return nil
}

func sameLocalPath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
}

func equalFiles(a, b []contract.SourceFile) bool {
	a = contract.SortSourceFiles(a)
	b = contract.SortSourceFiles(b)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func normalizeEditorGenSymbol(rel string, data []byte) []byte {
	// Registration suffix is editor-session noise; the codebase already
	// normalizes it for symbol fingerprinting. Canonicalize here so
	// EditorGenDigest (and thus L3 identity) is stable across no-op rebuilds.
	if rel == generation.EditorGenSymbolName {
		return generation.NormalizeSymbolBytes(data)
	}
	return data
}

func scanFiles(ctx context.Context, root string, include func(rel string) bool, normalize func(rel string, data []byte) []byte) ([]contract.SourceFile, error) {
	// Collect candidate paths first (walk order is deterministic),
	// then read+hash them in parallel into indexed slots. Output is
	// sorted by path exactly as the sequential version produced, so
	// identity fingerprints are unchanged.
	type cand struct{ full, rel string }
	var cands []cand
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !include(rel) {
			return nil
		}
		cands = append(cands, cand{full: p, rel: rel})
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]contract.SourceFile, len(cands))
	var mu sync.Mutex
	var firstErr error
	workers := parallel.DefaultWorkers()
	parallel.ForContext(ctx, workers, len(cands), func(_, j int) {
		data, err := os.ReadFile(cands[j].full)
		if err != nil {
			mu.Lock()
			if firstErr == nil {
				firstErr = err
			}
			mu.Unlock()
			return
		}
		if normalize != nil {
			data = normalize(cands[j].rel, data)
		}
		sum := sha256.Sum256(data)
		out[j] = contract.SourceFile{
			Path: cands[j].rel, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data)),
		}
	})
	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}
