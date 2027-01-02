package session

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/lower"
	"craftland/compiler/internal/parallel"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/validate"
)

// RuleCompileFailed marks a compile that aborted at a stage
// boundary (the underlying stage diagnostics ride along).
const RuleCompileFailed contract.RuleID = "session.compile_failed"

// Mode selects the stock-flag bundle shape: the full bundle,
// graphs
// without the manifest, keepname file naming with JSON
// sidecars, or the metadata graph strip. Manifest is an
// independent switch (stock -g).
type Mode uint8

const (
	ModeFull Mode = iota
	ModeGraphOnly
	ModeKeepName
	ModeMetadata
)

// Request is one compile invocation. Generation carries the
// mirror, builtin/editor library sources and the parsed
// editor snapshot; Files are the project sources. Roles nil
// means "infer the operand-role profile from builtin
// signatures" (roles.go); an explicit map is used verbatim.
type Request struct {
	Generation *toolchain.Generation
	Files      []source.File
	Roles      map[uint64]assembly.OperandRole
	Gate       sema.PlatformGate
	Mode       Mode
	Manifest   bool
	// Cache, when non-nil, enables the L3 exact-bundle cache:
	// a hit returns the stored bundle + oracle without
	// compiling; a miss compiles and publishes best-effort
	// (publish failures never fail the compile).
	Cache *blobstore.Store
	// Workers caps the deterministic stage pools (parse, lower,
	// emit, validate); 0 selects parallel.DefaultWorkers.
	// Worker count never changes output (canonical merges).
	Workers int
	// Debug is the stock -d mode: debug compiles keep
	// StdLibrary log/assert calls; the
	// default strips them. It changes output bytes, so the
	// L3 cache key carries it (see cache.go).
	Debug bool
	// CacheNamespace namespaces L3 entries by producer
	// version (backend stamps ProducerVersion): bumping the
	// producer version on any output-affecting compiler
	// change makes old entries unreachable instead of
	// silently serving stale bundles. Empty = no namespace
	// part (direct session callers/tests).
	CacheNamespace string
	// WantIndex asks for the registry symbol index on the
	// result (editor consumers). It bypasses the L3 hit,
	// which stores no registry.
	WantIndex bool
}

// Result is the compile outcome: a fail-closed empty bundle
// whenever Diags carries errors.
type Result struct {
	Bundle assembly.Bundle
	Diags  *contract.Bag
	// CacheHit reports the bundle came from the L3 exact-bundle
	// store without running the pipeline (surfaces the outcome
	// to backend/studiowrap telemetry so a hit is a recorded
	// fact, not an emitMs inference).
	CacheHit bool
	// ReturnOracle answers parity's return-class witness
	// queries from this compile's own registry. Nil on abort
	// paths that never reached a completed check.
	ReturnOracle sema.ReturnClassOracle
	// Index is the registry symbol index, populated only
	// when Request.WantIndex was set (and the pipeline ran;
	// L3 hits are bypassed in that case, abort paths stay
	// nil).
	Index []sema.IndexEntry
}

// parseAll parses files in parallel (per-file Bags, merged in
// input order): FileIDs are assigned before the pool runs, each
// worker writes only its own slot, and diagnostics merge in file
// order — output identical for any worker count.
func parseAll(files []source.File, bag *contract.Bag, workers int) []*ast.File {
	// Copy so FileID assignment never mutates the caller's slice.
	files = append([]source.File(nil), files...)
	for i := range files {
		files[i].ID = contract.FileID(i + 1)
	}
	type parsed struct {
		file *ast.File
		bag  *contract.Bag
	}
	results := parallel.Map(context.Background(), parallel.Effective(workers), len(files), func(i int) parsed {
		b := &contract.Bag{}
		return parsed{file: parser.ParseFile(files[i], b), bag: b}
	})
	out := make([]*ast.File, 0, len(files))
	for _, r := range results {
		bag.Merge(r.bag)
		if r.file != nil {
			out = append(out, r.file)
		}
	}
	return out
}

// checkGraphFileImports enforces stock's grammar-level
// requirement that a graph file carries at least one
// import declaration: stock reports a plain syntax error
// at the file's first token and never binds the file
// (probes 2026-12-31: import-less .fcg rejects at 1:0
// regardless of body validity; every real project file
// imports). The parser stays lenient (hermetic sema
// fixtures parse import-less files), so the rule lives at
// the session boundary where stock's loader applies it.
func (p *pipeline) checkGraphFileImports(project []*ast.File) {
	for i, f := range project {
		if f == nil || f.Kind != ast.GraphFileKind || len(f.Imports) > 0 {
			continue
		}
		if i >= len(p.req.Files) {
			continue
		}
		text := firstTokenText(p.req.Files[i].Bytes)
		if text == "" {
			continue
		}
		p.bag.Add(contract.Diagnostic{
			Rule:     contract.RuleFrontendParseError,
			Severity: contract.SeverityError,
			Phase:    contract.PhaseFrontend,
			Span:     f.Span_,
			Message:  fmt.Sprintf("mismatched input '%s' expecting 'import'", text),
		})
	}
}

// firstTokenText returns the first lexer-visible token's
// text (identifier run or single punctuation byte) after
// BOM, whitespace, and comments.
func firstTokenText(b []byte) string {
	s := string(b)
	s = strings.TrimPrefix(s, "\ufeff")
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		if strings.HasPrefix(s, "//") {
			if i := strings.IndexByte(s, '\n'); i >= 0 {
				s = s[i+1:]
				continue
			}
			return ""
		}
		if strings.HasPrefix(s, "/*") {
			if i := strings.Index(s, "*/"); i >= 0 {
				s = s[i+2:]
				continue
			}
			return ""
		}
		break
	}
	if s == "" {
		return ""
	}
	c := s[0]
	if c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
		i := 1
		for i < len(s) && (s[i] == '_' || (s[i] >= 'a' && s[i] <= 'z') || (s[i] >= 'A' && s[i] <= 'Z') || (s[i] >= '0' && s[i] <= '9')) {
			i++
		}
		return s[:i]
	}
	return s[:1]
}

func abort(bag *contract.Bag, stage string) Result {
	bag.Errorf(RuleCompileFailed, contract.PhaseSession, contract.Span{}, "session: compile aborted at %s", stage)
	return Result{Diags: bag}
}

// pipeline carries one Compile invocation's stage-to-stage
// state: each stage method runs one segment, aborting with
// the same stage names. The state fields are exactly the
// values that cross stage boundaries.
type pipeline struct {
	req      Request
	gen      *toolchain.Generation
	ed       *toolchain.EditorSnapshot
	bag      *contract.Bag
	cacheKey string

	builtin  []*ast.File
	project  []*ast.File
	reg      *sema.Registry
	al       *alloc.Allocator
	res      sema.CheckResult
	irFiles  []*ir.File
	roles    map[uint64]assembly.OperandRole
	graphRes emit.Result
	asms     []emit.EmittedAssembly
	tables   assembly.SymbolTables
	bundle   assembly.Bundle
	out      assembly.Bundle
}

// abort mirrors the package-level abort for stage methods.
func (p *pipeline) abort(stage string) *Result {
	r := abort(p.bag, stage)
	return &r
}

// abortResult returns the current bag as a terminal Result
// (early setup exits before any stage runs).
func (p *pipeline) abortResult() *Result {
	return &Result{Diags: p.bag}
}

// Compile runs the whole pipeline once and returns the
// materialized (mode-transformed) bundle. The untransformed
// full bundle is independently validated before any mode
// transform, so graph-only modes cannot smuggle invalid wire.
func Compile(req Request) Result {
	p := &pipeline{req: req, bag: &contract.Bag{}}
	for _, stage := range []func() *Result{p.setup, p.front, p.emit, p.assemble, p.validateMode, p.finish} {
		if r := stage(); r != nil {
			return *r
		}
	}
	// Unreachable: finish always returns the final Result.
	return Result{Diags: p.bag}
}

// setup resolves the generation and performs the L3 lookup
// (a hit returns without compiling).
func (p *pipeline) setup() *Result {
	p.gen = p.req.Generation
	if p.gen == nil {
		p.bag.Error(contract.RuleSessionMissingGeneration, contract.PhaseSession, contract.Span{}, "session: nil generation")
		return p.abortResult()
	}
	if err := p.gen.ValidatePins(); err != nil {
		p.bag.Errorf(contract.RuleID("session.generation"), contract.PhaseSession, contract.Span{}, "session: generation: %v", err)
		return p.abortResult()
	}
	p.ed = p.gen.Editor

	// L3 exact-bundle lookup: keyed by everything that can
	// change the output; a hit skips the whole pipeline.
	// WantIndex bypasses the hit: the stored bundle carries
	// no registry to index.
	if p.req.Cache != nil && !p.req.WantIndex {
		p.cacheKey = l3CacheKey(p.req, p.gen)
		if bundle, oracle, err := loadCacheEntry(p.req.Cache, p.cacheKey); err == nil {
			r := Result{Bundle: bundle, Diags: &contract.Bag{}, ReturnOracle: oracle, CacheHit: true}
			return &r
		}
		// Missing or undecodable entry (format drift,
		// evicted file blob): fall through to a full
		// compile; the publish below re-stores what is
		// missing (per-file blobs make this incremental).
	}

	return nil
}

// front parses, builds the registry, checks, interns derived
// types and lowers to IR.
func (p *pipeline) front() *Result {
	project := parseAll(p.req.Files, p.bag, p.req.Workers)
	p.project = project
	p.builtin = parseAll(p.gen.Libs, p.bag, p.req.Workers)
	editorLibs := parseAll(p.gen.EditorLibs, p.bag, p.req.Workers)
	p.checkGraphFileImports(project)
	if p.bag.HasErrors() {
		return p.abort("parse")
	}

	p.reg = sema.Build(project, p.builtin, editorLibs, p.ed)
	p.reg.AttachMirror(p.gen.Mirror)
	p.reg.AttachImplicitEnums(dialect.ImplicitEnumValues())
	// Seed and reserved set are generation data (toolchain owns
	// the editor snapshot) and cross into the allocator in the
	// domain ID type (Audit-0 finding: reserved was previously
	// dropped here, alloc.New(seed, nil)).
	p.al = alloc.New(p.gen.SeedEff(), p.gen.Reserved())
	p.reg.AttachAllocator(p.al)
	p.reg.AllocateNamedSymbols(p.al)
	p.res = sema.CheckProgram(p.reg, project, p.req.Gate)
	p.bag.Merge(p.res.Diags)
	if p.bag.HasErrors() {
		return p.abort("check")
	}
	p.reg.InternDerivedTypes(&p.res)
	p.al.FreezeTypes()
	var lowerBag *contract.Bag
	p.irFiles, lowerBag = lower.LowerProject(project, &p.res, p.reg, p.al, p.req.Workers)
	p.bag.Merge(lowerBag)
	// Fail closed on derived shapes lower requested but the
	// pre-intern walk missed (D2): before this gate they fell
	// back to storage projections silently (A-UIW).
	for _, key := range p.al.MissingTypes() {
		p.bag.Errorf(contract.RuleID("session.missing_derived"), contract.PhaseSession, contract.Span{}, "derived type %q was not pre-interned before freeze", key)
	}
	if p.bag.HasErrors() {
		return p.abort("lower")
	}

	return nil
}

// emit infers roles, encodes graphs and assemblies, and binds
// assembly generics against the frozen symbol tables.
func (p *pipeline) emit() *Result {
	p.roles = p.req.Roles
	if p.roles == nil {
		p.roles = InferRoles(p.builtin, p.gen.Mirror, p.bag)
		if p.bag.HasErrors() {
			return p.abort("roles")
		}
	}

	deps := emit.Deps{
		IntrinsicAPIs: emit.BuildIntrinsicAPIs(p.reg.APIID),
		GraphID:       assembly.GraphIDFunc(p.ed), DisplayPath: assembly.DisplayPathFunc(),
		HasEditor: p.ed != nil, TupleAssembly: p.ed != nil && p.ed.Contract.TupleAssembly,
		Debug: p.req.Debug,
	}
	if p.req.Cache != nil {
		// Per-file emit cache (L2): unchanged graphs and
		// assemblies skip emit entirely; keys derive from
		// source+interface+generation digests
		// (emitKeyFuncs).
		deps.MsgCache = msgEmitCache{store: p.req.Cache}
		deps.GraphKey, deps.AssemblyKey = p.emitKeyFuncs()
	}
	p.graphRes = emit.EmitGraphs(p.irFiles, deps, p.req.Workers)
	p.bag.Merge(p.graphRes.Diags)
	var asmBag *contract.Bag
	if len(p.graphRes.Graphs) > 0 {
		p.asms, asmBag = emit.EmitAssemblies(p.irFiles, deps, p.req.Workers)
	}
	// Header-only projects (no graphs) emit no assemblies:
	// stock's bill for an unimported header file is an empty
	// manifest (probe S006_alias).
	p.bag.Merge(asmBag)
	if p.bag.HasErrors() {
		return p.abort("emit")
	}

	// Frozen join tables built once (D5): generics binding,
	// facts derivation, the dependency index, manifest input
	// and validate all read these instead of re-resolving.
	p.tables = assembly.BuildSymbolTables(p.reg, p.al)
	text := assembly.BindingNames(p.tables.ByNumber)
	for _, pin := range dialect.Pins() {
		text[dialect.ID(pin.ID)] = pin.Name
	}
	for id, name := range assembly.DerivedFuncNames(p.al) {
		text[id] = name
	}
	if _, gb := assembly.BindAssemblyGenerics(p.asms, text); gb.HasErrors() {
		p.bag.Merge(gb)
		return p.abort("generics")
	}

	return nil
}

// assemble derives facts, builds the dependency index and
// manifest, validates rows, and materializes the bundle.
func (p *pipeline) assemble() *Result {
	// Reviewed element-enum resolution table: the dialect
	// implicit values; only builtin element requests are
	// recorded, so no editor overlay is needed.
	resolved := map[string]sema.ElementEnumValue{}
	for k, v := range dialect.ImplicitEnumValues() {
		resolved[k] = sema.ElementEnumValue{Name: v.Name, Integer: v.Integer, Str: v.Str, IsString: v.IsString}
	}
	factsByFile, factsBag := assembly.DeriveFacts(p.irFiles, p.tables, p.res.Elements, resolved)
	p.bag.Merge(factsBag)
	idx, idxBag := assembly.BuildIndex(p.asms, p.ed, p.tables)
	p.bag.Merge(idxBag)
	if p.bag.HasErrors() {
		return p.abort("facts")
	}
	// GraphRow reads only the frozen index and per-graph
	// facts, so rows fan out on the pool into per-index slots
	// and merge in graph order.
	graphs := p.graphRes.Graphs
	type graphRow struct {
		row assembly.DependencyRow
		bag *contract.Bag
	}
	rowResults := parallel.Map(context.Background(), parallel.Effective(p.req.Workers), len(graphs), func(i int) graphRow {
		row, rowBag := idx.GraphRow(graphs[i].Msg, factsByFile[graphs[i].Path], p.roles)
		return graphRow{row: row, bag: rowBag}
	})
	rows := map[string]assembly.DependencyRow{}
	for i, g := range graphs {
		p.bag.Merge(rowResults[i].bag)
		rows[g.Path] = rowResults[i].row
	}
	if p.bag.HasErrors() {
		return p.abort("graphrow")
	}

	manifest, manBag := assembly.BuildManifest(p.irFiles, p.graphRes.Graphs, rows, factsByFile, p.ed, manifestInput(p.reg, p.tables, p.res.Elements, resolved))
	p.bag.Merge(manBag)
	if p.bag.HasErrors() {
		return p.abort("manifest")
	}
	if vb := idx.ValidateRows(*manifest); vb.HasErrors() {
		p.bag.Merge(vb)
		return p.abort("manifest-validate")
	}

	var matBag *contract.Bag
	p.bundle, matBag = assembly.Materialize(assembly.BundleInput{
		Graphs: p.graphRes.Graphs, Assemblies: p.asms, Manifest: manifest, Editor: p.ed,
	}, p.bag)
	p.bag.Merge(matBag)
	if p.bag.HasErrors() {
		return p.abort("materialize")
	}

	return nil
}

// validateMode independently validates the materialized bundle
// and applies the requested output mode transform.
func (p *pipeline) validateMode() *Result {
	allocatedEnums := map[dialect.ID]string{}
	for id, sym := range p.tables.ByNumber {
		if sym.Module.Origin == sema.OriginEditor && sym.Kind == sema.KindEnum {
			allocatedEnums[id] = sym.Name
		}
	}
	derivedIDs := assembly.DerivedNames(p.al)
	if vb := validate.Validate(validate.Options{
		Files: p.bundle.Files, Msgs: p.bundle.Msgs, Editor: p.ed, Mirror: p.gen.Mirror,
		AllocatedEnums: allocatedEnums, DerivedIDs: derivedIDs, Roles: p.roles,
		Workers: p.req.Workers,
	}); vb.HasErrors() {
		p.bag.Merge(vb)
		return p.abort("validate")
	}

	var modeBag *contract.Bag
	p.out, modeBag = applyMode(p.bundle, p.req.Mode, p.req.Manifest, p.graphRes.Graphs, p.ed)
	p.bag.Merge(modeBag)
	if p.bag.HasErrors() {
		return p.abort("mode")
	}
	return nil
}

// finish builds the return oracle and publishes to L3.
func (p *pipeline) finish() *Result {
	oracle := newReturnOracle(p.reg)
	result := Result{Bundle: p.out, Diags: p.bag, ReturnOracle: oracle}
	if p.req.WantIndex {
		result.Index = p.reg.Index()
	}
	if p.req.Cache != nil {
		_ = publishCacheEntry(p.req.Cache, p.cacheKey, p.out, oracle) // best-effort publish
	}
	return &result
}

// manifestInput derives the session-owned manifest edges
// from the registry and the frozen symbol tables: builtin/
// editor module base names (extension stripped) for
// ModuleDepend, and element-enum numeric keys. No stems are
// scanned in wire; every edge comes from a resolved import.
func manifestInput(reg *sema.Registry, tables assembly.SymbolTables, elements *sema.ElementEnumRecorder, resolved map[string]sema.ElementEnumValue) *assembly.ManifestInput {
	in := &assembly.ManifestInput{ScriptImports: map[string][]string{}, EnumIDs: map[string]dialect.ID{}}
	// Element-enum numeric keys (stock manifest shape): join
	// frozen enum IDs by type name through the single
	// SymbolTables join. The join walks the FORWARD Joined
	// map, not the reverse ByNumber: stock numeric IDs are
	// not globally unique across kinds/files (mirror:
	// VFXType and EffectType both carry 29), so the reverse
	// map silently loses every enum whose ID collides with a
	// later-written symbol (digapet VFXType fell back to a
	// name key). Name collisions across modules keep the
	// lowest ID (facts merge program-wide by name already,
	// so the join key space matches).
	type enumJoin struct {
		name string
		id   dialect.ID
	}
	joins := make([]enumJoin, 0, len(tables.Joined))
	for symID, id := range tables.Joined {
		if symID.Kind != sema.KindEnum || id == 0 {
			continue
		}
		joins = append(joins, enumJoin{name: symID.Name, id: id})
	}
	sort.Slice(joins, func(i, j int) bool {
		if joins[i].id != joins[j].id {
			return joins[i].id < joins[j].id
		}
		return joins[i].name < joins[j].name
	})
	for _, j := range joins {
		if _, dup := in.EnumIDs[j.name]; !dup {
			in.EnumIDs[j.name] = j.id
		}
	}
	// Element-enum grouping is assembly's shape (encounter
	// order, dedupe, numeric-key join); session derives the
	// EnumIDs join above and the resolved values only.
	if groups := assembly.GroupElementEnumValues(elements, resolved, in.EnumIDs); groups != nil {
		in.ElementEnumValueIDs = groups
	}
	modules := map[string]bool{}
	for _, mod := range reg.TopoOrder() {
		for _, imp := range reg.ImportsOf(mod) {
			target := imp.Module
			base := target.Path
			if i := strings.LastIndexByte(base, '/'); i >= 0 {
				base = base[i+1:]
			}
			name := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(base, ".fcc"), ".fcg"), ".fct")
			switch target.Origin {
			case sema.OriginProject:
				if mod.Origin == sema.OriginProject && target.Path != "" {
					in.ScriptImports[mod.Path] = append(in.ScriptImports[mod.Path], target.Path)
				}
			case sema.OriginBuiltin, sema.OriginEditor:
				if name != "" {
					modules[name] = true
				}
			}
		}
	}
	for name := range modules {
		in.ModuleDepend = append(in.ModuleDepend, name)
	}
	sort.Strings(in.ModuleDepend)
	// ScriptImports keep ImportsOf source order; BuildManifest
	// unions their blob IDs into row Scripts and sorts+compacts.
	// Stock repeats them x3 instead - intentional delta
	// (matrix manifest-scripts-order).
	return in
}
