package compiler

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"craftland/compiler/contract"
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/incremental"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/snapshot"
	"craftland/compiler/internal/syntax"
	"craftland/compiler/internal/validate"
)

// Backend is the emitter implementation of contract.CompilerBackend. It
// reads the pinned toolchain libraries and EditorGen snapshot but never
// spawns the stock compiler executable.
type Backend struct {
	registry   *dialect.Registry
	graphCache *incremental.GraphCache // optional test hook; nil opens cache from CompileOptions
}

// NewBackend returns a reusable emitter backend using the embedded dialect
// registry.
func NewBackend() *Backend { return &Backend{} }

// NewBackendWithGraphCacheDir returns a backend whose L2 graph cache is
// pre-opened at dir (test hook for cache-statistics assertions).
func NewBackendWithGraphCacheDir(dir string) *Backend {
	return &Backend{graphCache: incremental.OpenGraphCache(incremental.OpenParseCache(dir))}
}

// NewBackendWithRegistry returns a backend pinned to an explicit dialect
// registry. Hermetic tests and alternate reviewed toolchains use it; normal
// callers should use NewBackend.
func NewBackendWithRegistry(registry *dialect.Registry) *Backend {
	return &Backend{registry: registry}
}

func (b *Backend) Name() string    { return contract.GeneratorName }
func (b *Backend) Version() string { return contract.GeneratorVersion }
func (b *Backend) Dialect() string {
	if b != nil && b.registry != nil {
		all := b.registry.All()
		if len(all) != 0 {
			return all[0].ID
		}
	}
	return dialect.OB56DialectID
}

// CompileError carries deterministic diagnostics for an uncompilable
// project. It still allows callers to inspect the partial bundle verdict.
type CompileError struct {
	Diagnostics []contract.Diagnostic
}

func (e *CompileError) Error() string {
	if len(e.Diagnostics) == 0 {
		return "compile failed"
	}
	return fmt.Sprintf("compile failed with %d diagnostic(s): %s", len(e.Diagnostics), e.Diagnostics[0].Message)
}

// Compile implements contract.CompilerBackend.
func (b *Backend) Compile(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions) (contract.VerifiedBundle, error) {
	return b.compile(ctx, in, opts, nil)
}

// ParitySourceData is the raw source snapshot CompileForParity hands
// to the backend parity comparator (V2-4c): plain syntax index plus
// the generation identity it was built for.
type ParitySourceData struct {
	Index     *syntax.ProjectIndex
	Identity  contract.BundleIdentity
	AssetsDir string

	// Plans and the allocator snapshot let the parity comparator bind
	// typeof witnesses from this compile instead of replaying emission.
	// Plans is nil when no typeof marks were recorded (or on cache-hit
	// compiles whose graphs were reused rather than lowered).
	Plans        map[string]emit.TypeOperandPlan
	AllocTypes   map[string]uint64
	AllocProps   map[string]uint64
	AllocDerived map[string]alloc.DerivedType
}

// CompileForParity also returns the raw source index. Comparison still builds
// its own declaration registry, bindings and witnesses from that syntax.
func (b *Backend) CompileForParity(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions) (contract.VerifiedBundle, *ParitySourceData, error) {
	var source *ParitySourceData
	bundle, err := b.compile(ctx, in, opts, &source)
	return bundle, source, err
}

// L2GraphCacheStats is the exported counter snapshot for tests.
type L2GraphCacheStats = incremental.GraphStats

// GraphCacheStats returns the L2 cache counters for the test-hook
// cache installed on this backend (zero when none is installed).
func (b *Backend) GraphCacheStats() (hits, misses, corrupt, stores int64) {
	if b == nil || b.graphCache == nil {
		return 0, 0, 0, 0
	}
	s := b.graphCache.Stats()
	return s.Hits, s.Misses, s.Corrupt, s.Stores
}

// BuildProjectIndex indexes a project directory for parity comparison
// when no prepared inputs are pinned (backend use).
func BuildProjectIndex(root string) (*syntax.ProjectIndex, error) {
	idx, err := buildProjectIndex(root, true, nil, 1)
	if err != nil {
		return nil, err
	}
	return &idx.ProjectIndex, nil
}

// IndexPreparedSources indexes prepared inputs (optionally through the
// machine-local parse cache at cacheDir) for parity comparison.
func IndexPreparedSources(ctx context.Context, in contract.PreparedInputs, workers int, cacheDir string) (*syntax.ProjectIndex, error) {
	idx, err := indexPreparedSources(ctx, in, nil, workers, incremental.OpenParseCache(cacheDir))
	if err != nil {
		return nil, err
	}
	return &idx.ProjectIndex, nil
}

func (b *Backend) compile(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions, paritySource **ParitySourceData) (contract.VerifiedBundle, error) {
	profile := emit.StartProfile()
	defer profile.Report()
	start := profile.Start()
	identity := in.Identity(contract.GeneratorName, contract.GeneratorVersion, contract.ValidatorVersion)
	fail := func(err error, diags []contract.Diagnostic) (contract.VerifiedBundle, error) {
		return contract.VerifiedBundle{
			Identity:        identity,
			Producer:        contract.GeneratorName,
			ProducerVersion: contract.GeneratorVersion,
			Diagnostics:     diags,
			Validation:      contract.ValidationResult{Valid: false, Errors: []string{err.Error()}},
		}, err
	}
	if err := ctx.Err(); err != nil {
		return fail(err, nil)
	}
	registry := b.registry
	var err error
	if registry == nil && in.DialectProfilesPath != "" {
		registry, err = dialect.LoadFile(in.DialectProfilesPath)
		if err != nil {
			return fail(fmt.Errorf("dialect profiles: %w", err), nil)
		}
	}
	if registry != nil && in.DialectID != "" {
		registry, err = registry.Select(in.DialectID)
		if err != nil {
			return fail(err, nil)
		}
	}
	genCtx, err := snapshot.VerifyWithContextRegistryContext(ctx, in, registry)
	profile.Record("verifySnapshot", start)
	if err != nil {
		return fail(err, nil)
	}
	var d *dialect.Descriptor
	if registry != nil {
		d, err = registry.DescriptorFor(genCtx.Profile)
	} else {
		d, err = dialect.DescriptorFor(genCtx.Profile)
	}
	if err != nil {
		return fail(err, nil)
	}
	if d.ID != in.DialectID {
		return fail(fmt.Errorf("dialect mismatch: inputs %q, toolchain %q", in.DialectID, d.ID), nil)
	}
	if genCtx.ProfileHash != in.ProfileHash || genCtx.RegistryHash != in.RegistryHash {
		return fail(fmt.Errorf("toolchain registry/profile hash drifted from PreparedInputs"), nil)
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = 1
	}
	var parseCache *incremental.ParseCache
	if opts.CacheDir != "" {
		parseCache = incremental.OpenParseCache(opts.CacheDir)
	}
	var graphCache *incremental.GraphCache
	if b != nil && b.graphCache != nil {
		graphCache = b.graphCache
	} else {
		graphCache = incremental.OpenGraphCache(parseCache)
	}

	start = profile.Start()
	editor, err := loader.LoadEditorSnapshot(genCtx, loader.EmitterContract{
		TupleAssembly:   d.Features.TupleAssembly,
		EnforcePlatform: d.Features.EnforcePlatform,
		IndexedUpdate:   d.Features.IndexedUpdate,
	}, in.EditorGenDir, parseCache.Sub("_editorgen"), loader.EditorGenKeySalt(in.EditorGenFiles))
	profile.Record("loadEditor", start)
	if err != nil {
		return fail(err, nil)
	}
	if editor.Profile.ProfileHash != in.ProfileHash || editor.Profile.RegistryHash != in.RegistryHash {
		return fail(fmt.Errorf("EditorGen pairing drifted from PreparedInputs"), nil)
	}
	if err := ctx.Err(); err != nil {
		return fail(err, nil)
	}
	toolchainDir := in.ToolchainDir
	if toolchainDir == "" {
		toolchainDir = filepath.Dir(in.CompilerPath)
	}
	start = profile.Start()
	bs, err := loadBuiltinIndexContext(ctx, toolchainDir, builtinCacheKey{
		compilerHash:  in.CompilerHash,
		librariesHash: in.LibrariesHash,
		mirrorHash:    in.MirrorHash,
	}, parseCache.Sub("_builtin"))
	profile.Record("loadBuiltin", start)
	if err != nil {
		return fail(err, nil)
	}
	roles, err := emit.OperandRolesFor(bs, editor.Profile.Roles())
	if err != nil {
		return fail(err, nil)
	}
	idx, err := indexPreparedSources(ctx, in, profile, workers, parseCache)
	if err != nil {
		return fail(err, nil)
	}
	start = profile.Start()
	bi := bindIndexOf(idx)
	bi.Declarations = bind.NewDeclarationRegistry(&idx.ProjectIndex, bs, editor)
	bundle, err := emit.GenerateBundle(emit.BundleInput{Ctx: ctx, Index: bi, Profile: profile, Root: in.AssetsDir, BS: bs, Editor: editor, Roles: roles, Registry: b.registry, Debug: in.Debug, Workers: workers, Identity: identity, GraphCache: graphCacheInterface(graphCache)})
	profile.Record("generateBundle", start)
	if err != nil {
		return fail(err, nil)
	}
	if err := ctx.Err(); err != nil {
		return fail(err, nil)
	}
	if len(bundle.Diagnostics) != 0 {
		diags := diagnosticsFromRaw(bundle.Diagnostics)
		return fail(&CompileError{Diagnostics: diags}, diags)
	}
	start = profile.Start()
	files, err := bundle.MaterializeFiles()
	profile.Record("materializeFiles", start)
	if err != nil {
		return fail(err, nil)
	}
	start = profile.Start()
	proof := contract.ProofFor(identity, files)
	profile.Record("proof", start)
	editorDecl := generation.EditorDeclarations{
		Components: make(map[uint64]string, len(editor.Components)),
		Enums:      editor.EnumTypes,
		Events:     make(map[uint64]string, len(editor.Events)),
		Properties: make(generation.PartialFields, len(editor.Props)),
		Graphs:     make(map[string]map[string]bool, len(editor.GraphIDs)),
	}
	for name, id := range editor.Components {
		editorDecl.Components[id] = name
	}
	for site, ev := range editor.Events {
		editorDecl.Events[ev.ID] = loader.SymbolName(site)
	}
	for id, prop := range editor.Props {
		editorDecl.Properties[id] = generation.PartialField{Owner: prop.Owner, Component: prop.Component, Name: prop.Name}
	}
	for id, g := range editor.GraphIDs {
		fields := make(map[string]bool, len(g.FieldIDs))
		for fieldID := range g.FieldIDs {
			fields[fieldID] = true
		}
		editorDecl.Graphs[id] = fields
	}
	start = profile.Start()
	verdict := validate.Validate(validate.Options{
		Files: files, Identity: identity, Proof: proof,
		Context: editor.Profile, EditorGenDir: in.EditorGenDir, Editor: editorDecl,
		Workers: workers,
	})
	profile.Record("validate", start)
	out := contract.VerifiedBundle{
		Identity:        identity,
		Producer:        contract.GeneratorName,
		ProducerVersion: contract.GeneratorVersion,
		Files:           files,
		Proof:           proof,
		Validation:      verdict,
	}
	if !verdict.Valid {
		return out, fmt.Errorf("independent validation failed: %s", strings.Join(verdict.Errors, "; "))
	}
	if paritySource != nil {
		source := *idx
		source.profile = nil
		data := &ParitySourceData{Index: &source.ProjectIndex, Identity: identity, AssetsDir: in.AssetsDir}
		if bundle != nil && bundle.Alloc != nil {
			data.Plans = bundle.TypeOperandPlans
			data.AllocTypes = make(map[string]uint64, len(bundle.Alloc.Types))
			for k, v := range bundle.Alloc.Types {
				data.AllocTypes[k] = v
			}
			data.AllocProps = make(map[string]uint64, len(bundle.Alloc.Props))
			for k, v := range bundle.Alloc.Props {
				data.AllocProps[k] = v
			}
			data.AllocDerived = make(map[string]alloc.DerivedType, len(bundle.Alloc.DerivedTable()))
			for k, v := range bundle.Alloc.DerivedTable() {
				data.AllocDerived[k] = v
			}
		}
		*paritySource = data
	}
	return out, nil
}

func diagnosticsFromRaw(raw map[string]bool) []contract.Diagnostic {
	report := newPreviewDiagnostics(raw)
	out := make([]contract.Diagnostic, 0, len(report.issues))
	for _, issue := range report.issues {
		message := issue.code
		if issue.detail != "" {
			message += ": " + issue.detail
		}
		out = append(out, contract.Diagnostic{
			Severity: "error",
			File:     issue.file,
			Line:     issue.line,
			Column:   issue.column,
			Code:     issue.code,
			Message:  message,
		})
	}
	return out
}
