// Package backend is the public, stable entry point to the deterministic
// compiler engine for other workspace units such as the thin Studio wrapper.
// It exposes snapshot loading and the contract.CompilerBackend implementation
// without leaking internal compiler types.
package backend

import (
	"context"

	"craftland/compiler/contract"
	engine "craftland/compiler/internal/compiler"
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

// Name implements contract.CompilerBackend.
func (b *Backend) Name() string { return b.inner.Name() }

// Version implements contract.CompilerBackend.
func (b *Backend) Version() string { return b.inner.Version() }

// Dialect implements contract.CompilerBackend.
func (b *Backend) Dialect() string { return b.inner.Dialect() }

// ParityRequest identifies one stock output directory and one emitter bundle
// file map for canonical (ID-independent) output comparison.
type ParityRequest = engine.ParityRequest

// ParityReport is the canonical stock-vs-emitter parity verdict.
type ParityReport = engine.ParityReport

// ParitySourceIndex is an opaque source index for one prepared generation.
type ParitySourceIndex = engine.ParitySourceIndex

// CompareOutputs compares a stock output directory with emitter bundle files
// at the canonical name/owner level. Stock allocates symbol IDs independently
// per run, so byte equality is not a parity signal.
func CompareOutputs(req ParityRequest) (ParityReport, error) {
	return engine.CompareOutputs(req)
}

// Compile implements contract.CompilerBackend.
func (b *Backend) Compile(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions) (contract.VerifiedBundle, error) {
	return b.inner.Compile(ctx, in, opts)
}

// CompileForParity returns a source index alongside the verified bundle.
func (b *Backend) CompileForParity(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions) (contract.VerifiedBundle, *ParitySourceIndex, error) {
	return b.inner.CompileForParity(ctx, in, opts)
}
