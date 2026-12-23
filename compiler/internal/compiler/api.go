package compiler

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"craftland/compiler/contract"
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/carrier"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/incremental"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/snapshot"
	"craftland/compiler/internal/source"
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
	return b.compile(ctx, in, opts, nil, nil)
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
	bundle, err := b.compile(ctx, in, opts, &source, nil)
	return bundle, source, err
}

// PinnedInputs is a fully-harvested compile context: generation
// context, descriptor, editor snapshot, builtin index and operand
// roles, all loaded once at session creation. Compiling with pinned
// inputs skips the snapshot re-verification reload — safety against
// drift comes from the source Manager's immutable bytes plus the
// wrapper's per-project lock, not from re-reading the toolchain.
// The unpinned Compile path remains for callers that only hold
// PreparedInputs (tests, dev CLI) and behaves exactly as before.
type PinnedInputs struct {
	GenCtx     *generation.Context
	Descriptor *dialect.Descriptor
	Registry   *dialect.Registry
	Editor     *loader.EditorSnapshot
	Builtin    *loader.BuiltinSymbol
	Roles      map[uint64]generation.OperandRole
	// Source is the single-read Manager for project+EditorGen files.
	// Indexing and emit consume its bytes; nil means the compile path
	// loads a Manager itself (unpinned legacy flow).
	Source *source.Manager
	// Opcodes/Carriers are the descriptor-fed generation tables.
	Opcodes  bind.OpcodeTable
	Carriers *carrier.Registry
}

// PinInputs harvests editor/builtin/roles for already-verified inputs
// and genCtx. Callers (backend.Session) verify the snapshot once at
// load time, then pin everything here so Compile never re-reads the
// toolchain or EditorGen.
func (b *Backend) PinInputs(ctx context.Context, in contract.PreparedInputs, genCtx *generation.Context, d *dialect.Descriptor, registry *dialect.Registry, cacheDir string, mgr *source.Manager) (*PinnedInputs, error) {
	var parseCache *incremental.ParseCache
	if cacheDir != "" {
		parseCache = incremental.OpenParseCache(cacheDir)
	}
	return b.pinFromContext(ctx, in, genCtx, d, registry, parseCache, nil, mgr)
}

// CompilePinned compiles with previously pinned inputs (see PinInputs).
func (b *Backend) CompilePinned(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions, pinned *PinnedInputs) (contract.VerifiedBundle, error) {
	return b.compile(ctx, in, opts, nil, pinned)
}

// CompileForParityPinned is CompilePinned plus the parity source data.
func (b *Backend) CompileForParityPinned(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions, pinned *PinnedInputs) (contract.VerifiedBundle, *ParitySourceData, error) {
	var source *ParitySourceData
	bundle, err := b.compile(ctx, in, opts, &source, pinned)
	return bundle, source, err
}

func (b *Backend) pinFromContext(ctx context.Context, in contract.PreparedInputs, genCtx *generation.Context, d *dialect.Descriptor, registry *dialect.Registry, parseCache *incremental.ParseCache, profile *emit.Profile, mgr *source.Manager) (*PinnedInputs, error) {
	start := profile.Start()
	editor, err := loader.LoadEditorSnapshotFromManager(genCtx, loader.EmitterContract{
		TupleAssembly:   d.Features.TupleAssembly,
		EnforcePlatform: d.Features.EnforcePlatform,
		IndexedUpdate:   d.Features.IndexedUpdate,
	}, in.EditorGenDir, parseCache.Sub("_editorgen"), loader.EditorGenKeySalt(in.EditorGenFiles), mgr)
	profile.Record("loadEditor", start)
	if err != nil {
		return nil, err
	}
	if editor.Profile.ProfileHash != in.ProfileHash || editor.Profile.RegistryHash != in.RegistryHash {
		return nil, fmt.Errorf("EditorGen pairing drifted from PreparedInputs")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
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
		return nil, err
	}
	roles, err := emit.OperandRolesFor(bs, editor.Profile.Roles())
	if err != nil {
		return nil, err
	}
	opcodes, err := bind.OpcodesForDescriptor(d)
	if err != nil {
		return nil, err
	}
	carriers, err := carrier.ForDescriptor(d)
	if err != nil {
		return nil, err
	}
	if d.WireSchema != "" {
		if err := wire.UseWireSchema(d.WireSchema); err != nil {
			return nil, err
		}
	}
	return &PinnedInputs{GenCtx: genCtx, Descriptor: d, Registry: registry, Editor: editor, Builtin: bs, Roles: roles, Source: mgr, Opcodes: opcodes, Carriers: carriers}, nil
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
	idx, err := indexPreparedSources(ctx, in, nil, workers, incremental.OpenParseCache(cacheDir), nil)
	if err != nil {
		return nil, err
	}
	return &idx.ProjectIndex, nil
}

func (b *Backend) compile(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions, paritySource **ParitySourceData, pinned *PinnedInputs) (contract.VerifiedBundle, error) {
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

	// Pinned path: everything was harvested once at session load; the
	// checks below are in-memory hash comparisons only, no disk reads.
	// Unpinned path: verify the snapshot from disk, then pin the same
	// structures for the remainder of this compile.
	var genCtx *generation.Context
	var d *dialect.Descriptor
	var editor *loader.EditorSnapshot
	var bs *loader.BuiltinSymbol
	var roles map[uint64]generation.OperandRole
	var opcodes bind.OpcodeTable
	var carriers *carrier.Registry
	if pinned != nil {
		genCtx, d, editor, bs, roles = pinned.GenCtx, pinned.Descriptor, pinned.Editor, pinned.Builtin, pinned.Roles
		opcodes, carriers = pinned.Opcodes, pinned.Carriers
		if pinned.Registry != nil {
			registry = pinned.Registry
		}
		if d == nil || genCtx == nil || editor == nil || bs == nil {
			return fail(fmt.Errorf("pinned inputs incomplete"), nil)
		}
		if in.DialectID != "" && d.ID != in.DialectID {
			return fail(fmt.Errorf("dialect mismatch: inputs %q, toolchain %q", in.DialectID, d.ID), nil)
		}
		if genCtx.ProfileHash != in.ProfileHash || genCtx.RegistryHash != in.RegistryHash {
			return fail(fmt.Errorf("toolchain registry/profile hash drifted from PreparedInputs"), nil)
		}
	} else {
		genCtx, err = snapshot.VerifyWithContextRegistryContext(ctx, in, registry)
		profile.Record("verifySnapshot", start)
		if err != nil {
			return fail(err, nil)
		}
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
		loaded, perr := b.pinFromContext(ctx, in, genCtx, d, registry, parseCache, profile, nil)
		if perr != nil {
			return fail(perr, nil)
		}
		editor, bs, roles = loaded.Editor, loaded.Builtin, loaded.Roles
		opcodes, carriers = loaded.Opcodes, loaded.Carriers
	}
	var mgr *source.Manager
	if pinned != nil {
		mgr = pinned.Source
	}
	idx, err := indexPreparedSources(ctx, in, profile, workers, parseCache, mgr)
	if err != nil {
		return fail(err, nil)
	}
	start = profile.Start()
	bi := bindIndexOf(idx)
	bi.Opcodes = opcodes
	bi.Carriers = carriers
	bi.Declarations = bind.NewDeclarationRegistry(&idx.ProjectIndex, bs, editor)
	var readSource func(rel string) ([]byte, string, bool)
	if mgr != nil {
		readSource = func(rel string) ([]byte, string, bool) {
			f, ok := mgr.Get(rel)
			if !ok {
				return nil, "", false
			}
			return f.Bytes, f.Digest, true
		}
	}
	bundle, err := emit.GenerateBundle(emit.BundleInput{Ctx: ctx, Index: bi, Profile: profile, Root: in.AssetsDir, BS: bs, Editor: editor, Roles: roles, Registry: registry, Debug: in.Debug, Workers: workers, Identity: identity, GraphCache: graphCacheInterface(graphCache), ReadSource: readSource, Opcodes: opcodes, Carriers: carriers})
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
		Opcodes: d.Opcodes,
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
