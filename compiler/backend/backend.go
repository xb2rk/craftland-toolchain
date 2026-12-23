// Package backend is the public, stable entry point to the deterministic
// compiler engine for other workspace units such as the thin Studio wrapper.
// It exposes snapshot loading and the contract.CompilerBackend implementation
// without leaking internal compiler types.
package backend

import (
	"context"

	"craftland/compiler/contract"
	engine "craftland/compiler/internal/compiler"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/snapshot"
)

// ProducerName and ProducerVersion identify bundles emitted by this backend.
const (
	ProducerName    = contract.GeneratorName
	ProducerVersion = contract.GeneratorVersion
)

// LoadOptions describes one project snapshot to load for compilation.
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
	// DialectID pins one reviewed dialect by ID. Empty accepts the profile
	// that matches the pinned toolchain hashes.
	DialectID string
	// DialectProfilesPath optionally points at an alternate reviewed dialect
	// descriptor JSON file; empty uses the embedded production registry.
	DialectProfilesPath string
	// Registry optionally replaces the embedded production registry
	// (hermetic tests / alternate reviewed toolchains). Mutually exclusive
	// with DialectProfilesPath, enforced by the snapshot loader.
	Registry *dialect.Registry
	// CacheDir is a machine-local disk-cache root used at session load
	// time for the EditorGen/builtin indexes. Runtime-only: it never
	// affects bundle identity. Empty disables those disk caches.
	CacheDir string
}

// LoadInputs scans a project/toolchain and returns immutable prepared inputs.
func LoadInputs(ctx context.Context, opts LoadOptions) (contract.PreparedInputs, error) {
	in, _, err := snapshot.LoadWithContextContext(ctx, snapshot.LoadOptions{
		ProjectID:           opts.ProjectID,
		Kind:                opts.Kind,
		Root:                opts.Root,
		AssetsDir:           opts.AssetsDir,
		EditorGenDir:        opts.EditorGenDir,
		CompilerPath:        opts.CompilerPath,
		ToolchainDir:        opts.ToolchainDir,
		Debug:               opts.Debug,
		Optimize:            opts.Optimize,
		DialectID:           opts.DialectID,
		DialectProfilesPath: opts.DialectProfilesPath,
		Registry:            opts.Registry,
	})
	return in, err
}

// Backend adapts the internal emitter to contract.CompilerBackend.
type Backend struct {
	inner *engine.Backend
}

// New returns a reusable deterministic emitter backend.
func New() *Backend {
	return &Backend{inner: engine.NewBackend()}
}

// NewWithGraphCacheDir returns a backend with its L2 graph cache
// pre-opened at dir (test hook for cache-statistics assertions).
func NewWithGraphCacheDir(dir string) *Backend {
	return &Backend{inner: engine.NewBackendWithGraphCacheDir(dir)}
}

// Name implements contract.CompilerBackend.
func (b *Backend) Name() string { return b.inner.Name() }

// Version implements contract.CompilerBackend.
func (b *Backend) Version() string { return b.inner.Version() }

// Dialect implements contract.CompilerBackend.
func (b *Backend) Dialect() string { return b.inner.Dialect() }

// GraphCacheStats returns the L2 cache counters for tests.
func (b *Backend) GraphCacheStats() *engine.L2GraphCacheStats {
	h, m, c, s := b.inner.GraphCacheStats()
	return &engine.L2GraphCacheStats{Hits: h, Misses: m, Corrupt: c, Stores: s}
}

// GraphCacheHits returns the L2 cache hit counter for tests.
func (b *Backend) GraphCacheHits() int64 {
	hits, _, _, _ := b.inner.GraphCacheStats()
	return hits
}

// Compile implements contract.CompilerBackend.
func (b *Backend) Compile(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions) (contract.VerifiedBundle, error) {
	return b.inner.Compile(ctx, in, opts)
}

// CompileForParity returns a source index alongside the verified bundle.
func (b *Backend) CompileForParity(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions) (contract.VerifiedBundle, *ParitySourceIndex, error) {
	bundle, data, err := b.inner.CompileForParity(ctx, in, opts)
	if data == nil || err != nil {
		return bundle, nil, err
	}
	idx := &ParitySourceIndex{index: data.Index, identity: data.Identity, assetsDir: data.AssetsDir,
		snapTypes: data.AllocTypes, snapProps: data.AllocProps, snapDerived: data.AllocDerived}
	if len(data.Plans) > 0 {
		idx.plans = make(map[string]typeOperandPlan, len(data.Plans))
		for f, p := range data.Plans {
			idx.plans[f] = typeOperandPlan{root: p.Root, schema: p.Schema, marks: p.Marks}
		}
	}
	return bundle, idx, nil
}
