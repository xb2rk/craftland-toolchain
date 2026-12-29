package session

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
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

// Mode selects the stock-flag bundle shape (V3 assembly
// OutputMode transforms, Phase 6): the full bundle, graphs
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
	// Cache, when non-nil, enables the L3 exact-bundle cache
	// (Phase 9.1b): a hit returns the stored bundle + oracle
	// without compiling; a miss compiles and publishes
	// best-effort (publish failures never fail the compile).
	Cache *blobstore.Store
	// Workers caps the deterministic stage pools (parse, lower,
	// emit, validate); 0 selects parallel.DefaultWorkers.
	// Worker count never changes output (canonical merges).
	Workers int
}

// Result is the compile outcome: a fail-closed empty bundle
// whenever Diags carries errors.
type Result struct {
	Bundle assembly.Bundle
	Diags  *contract.Bag
	// ReturnOracle answers parity's return-class witness
	// queries from this compile's own registry (D7, after V1
	// CompileForParity). Nil on abort paths that never reached
	// a completed check.
	ReturnOracle sema.ReturnClassOracle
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
	slots := make([]*ast.File, len(files))
	bags := make([]*contract.Bag, len(files))
	parallel.ForContext(context.Background(), parallel.Effective(workers), len(files), func(_, i int) {
		b := &contract.Bag{}
		slots[i] = parser.ParseFile(files[i], b)
		bags[i] = b
	})
	out := make([]*ast.File, 0, len(files))
	for i := range files {
		mergeBag(bag, bags[i])
		if slots[i] != nil {
			out = append(out, slots[i])
		}
	}
	return out
}

func mergeBag(dst *contract.Bag, src *contract.Bag) {
	if src == nil {
		return
	}
	for _, d := range src.Items() {
		dst.Add(d)
	}
}

func abort(bag *contract.Bag, stage string) Result {
	bag.Errorf(RuleCompileFailed, contract.PhaseSession, contract.Span{}, "session: compile aborted at %s", stage)
	return Result{Diags: bag}
}

// Compile runs the whole pipeline once and returns the
// materialized (mode-transformed) bundle. The untransformed
// full bundle is independently validated before any mode
// transform, so graph-only modes cannot smuggle invalid wire.
func Compile(req Request) Result {
	bag := &contract.Bag{}
	gen := req.Generation
	if gen == nil {
		bag.Error(contract.RuleSessionMissingGeneration, contract.PhaseSession, contract.Span{}, "session: nil generation")
		return Result{Diags: bag}
	}
	if err := gen.ValidatePins(); err != nil {
		bag.Errorf(contract.RuleID("session.generation"), contract.PhaseSession, contract.Span{}, "session: generation: %v", err)
		return Result{Diags: bag}
	}
	ed := gen.Editor

	// L3 exact-bundle lookup (Phase 9.1b): keyed by everything
	// that can change the output; a hit skips the whole pipeline.
	var cacheKey string
	if req.Cache != nil {
		cacheKey = l3CacheKey(req, gen)
		if raw, ok := req.Cache.Get(cacheKey); ok {
			if bundle, oracle, err := decodeCacheEntry(raw); err == nil {
				return Result{Bundle: bundle, Diags: &contract.Bag{}, ReturnOracle: oracle}
			}
			// Undecodable entry (format drift): fall through to a
			// full compile; the publish below overwrites it.
		}
	}

	project := parseAll(req.Files, bag, req.Workers)
	builtin := parseAll(gen.Libs, bag, req.Workers)
	editorLibs := parseAll(gen.EditorLibs, bag, req.Workers)
	if bag.HasErrors() {
		return abort(bag, "parse")
	}

	reg := sema.Build(project, builtin, editorLibs, ed)
	reg.AttachMirror(gen.Mirror)
	// Seed and reserved set are generation data (toolchain owns
	// the editor snapshot) and cross into the allocator in the
	// domain ID type (Audit-0 finding: reserved was previously
	// dropped here, alloc.New(seed, nil)).
	al := alloc.New(gen.SeedEff(), gen.Reserved())
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)
	res := sema.CheckProgram(reg, project, req.Gate)
	mergeBag(bag, res.Diags)
	if bag.HasErrors() {
		return abort(bag, "check")
	}
	reg.InternDerivedTypes(&res)
	al.FreezeTypes()
	irFiles, lowerBag := lower.LowerProject(project, &res, reg, al, req.Workers)
	mergeBag(bag, lowerBag)
	// Fail closed on derived shapes lower requested but the
	// pre-intern walk missed (D2): before this gate they fell
	// back to storage projections silently (A-UIW).
	for _, key := range al.MissingTypes() {
		bag.Errorf(contract.RuleID("session.missing_derived"), contract.PhaseSession, contract.Span{}, "derived type %q was not pre-interned before freeze", key)
	}
	if bag.HasErrors() {
		return abort(bag, "lower")
	}

	roles := req.Roles
	if roles == nil {
		roles = InferRoles(builtin, gen.Mirror, bag)
		if bag.HasErrors() {
			return abort(bag, "roles")
		}
	}

	deps := emit.Deps{
		IntrinsicAPIs: emit.BuildIntrinsicAPIs(reg.APIID),
		GraphID:       assembly.GraphIDFunc(ed), DisplayPath: assembly.DisplayPathFunc(),
		HasEditor: ed != nil, TupleAssembly: ed != nil && ed.Contract.TupleAssembly,
	}
	graphRes := emit.EmitGraphs(irFiles, deps, req.Workers)
	mergeBag(bag, graphRes.Diags)
	asms, asmBag := emit.EmitAssemblies(irFiles, deps)
	mergeBag(bag, asmBag)
	if bag.HasErrors() {
		return abort(bag, "emit")
	}

	// Frozen join tables built once (D5): generics binding,
	// facts derivation, the dependency index, manifest input
	// and validate all read these instead of re-resolving.
	tables := assembly.BuildSymbolTables(reg, al)
	text := assembly.BindingNames(tables.ByNumber)
	for _, pin := range dialect.Pins() {
		text[dialect.ID(pin.ID)] = pin.Name
	}
	if _, gb := assembly.BindAssemblyGenerics(asms, text); gb.HasErrors() {
		mergeBag(bag, gb)
		return abort(bag, "generics")
	}

	// Reviewed element-enum resolution table (Phase 8 C7):
	// the dialect implicit values; only builtin element
	// requests are recorded, so no editor overlay is needed.
	resolved := map[string]sema.ElementEnumValue{}
	for k, v := range dialect.ImplicitEnumValues() {
		resolved[k] = sema.ElementEnumValue{Name: v.Name, Integer: v.Integer, Str: v.Str, IsString: v.IsString}
	}
	factsByFile, factsBag := assembly.DeriveFacts(irFiles, tables, res.Elements, resolved)
	mergeBag(bag, factsBag)
	idx, idxBag := assembly.BuildIndex(asms, ed, tables)
	mergeBag(bag, idxBag)
	if bag.HasErrors() {
		return abort(bag, "facts")
	}
	rows := map[string]assembly.DependencyRow{}
	for _, g := range graphRes.Graphs {
		row, rowBag := idx.GraphRow(g.Msg, factsByFile[g.Path], roles)
		mergeBag(bag, rowBag)
		rows[g.Path] = row
	}
	if bag.HasErrors() {
		return abort(bag, "graphrow")
	}

	manifest, manBag := assembly.BuildManifest(irFiles, graphRes.Graphs, rows, factsByFile, ed, manifestInput(reg, tables, res.Elements, resolved))
	mergeBag(bag, manBag)
	if bag.HasErrors() {
		return abort(bag, "manifest")
	}
	if vb := idx.ValidateRows(*manifest); vb.HasErrors() {
		mergeBag(bag, vb)
		return abort(bag, "manifest-validate")
	}

	bundle, matBag := assembly.Materialize(assembly.BundleInput{
		Graphs: graphRes.Graphs, Assemblies: asms, Manifest: manifest, Editor: ed,
	}, bag)
	mergeBag(bag, matBag)
	if bag.HasErrors() {
		return abort(bag, "materialize")
	}

	allocatedEnums := map[dialect.ID]string{}
	for id, sym := range tables.ByNumber {
		if sym.Origin == sema.OriginEditor && sym.Kind == sema.KindEnum {
			allocatedEnums[id] = sym.Name
		}
	}
	derivedIDs := assembly.DerivedNames(al)
	if vb := validate.Validate(validate.Options{
		Files: bundle.Files, Editor: ed, Mirror: gen.Mirror,
		AllocatedEnums: allocatedEnums, DerivedIDs: derivedIDs, Roles: roles,
		Workers: req.Workers,
	}); vb.HasErrors() {
		mergeBag(bag, vb)
		return abort(bag, "validate")
	}

	out, modeBag := applyMode(bundle, req.Mode, req.Manifest, graphRes.Graphs, ed)
	mergeBag(bag, modeBag)
	if bag.HasErrors() {
		return abort(bag, "mode")
	}
	oracle := newReturnOracle(reg)
	result := Result{Bundle: out, Diags: bag, ReturnOracle: oracle}
	if req.Cache != nil {
		if raw, err := encodeCacheEntry(out, oracle); err == nil {
			_ = req.Cache.Put(cacheKey, raw) // best-effort publish
		}
	}
	return result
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
	// SymbolTables join. Name collisions across modules
	// keep the lowest ID (facts merge program-wide by name
	// already, so the join key space matches).
	nums := tables.ByNumber
	ids := make([]dialect.ID, 0, len(nums))
	for id := range nums {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		sym := nums[id]
		if sym.Kind != sema.KindEnum {
			continue
		}
		if _, dup := in.EnumIDs[sym.Name]; !dup {
			in.EnumIDs[sym.Name] = id
		}
	}
	// Element-enum manifest values in recorder encounter
	// order (stock order is deterministic encounter order,
	// Phase 8 C7): group resolved values by enum type,
	// preserving first-reference order, keys joined to
	// numeric enum IDs when available.
	if elements != nil && resolved != nil {
		groups := map[string][]any{}
		seenVal := map[string]map[any]bool{}
		var keyOrder []string
		for _, req := range elements.Order() {
			v, ok := resolved[req.Key()]
			if !ok {
				continue // DeriveFacts reports unresolved fail-closed
			}
			key := req.Type
			if id, ok := in.EnumIDs[key]; ok {
				key = strconv.FormatInt(int64(id), 10)
			}
			var val any
			if v.IsString {
				val = v.Str
			} else {
				val = v.Integer
			}
			if seenVal[key] == nil {
				seenVal[key] = map[any]bool{}
			}
			if seenVal[key][val] {
				continue
			}
			seenVal[key][val] = true
			if _, exists := groups[key]; !exists {
				keyOrder = append(keyOrder, key)
			}
			groups[key] = append(groups[key], val)
		}
		if len(groups) > 0 {
			in.ElementEnumValueIDs = map[string]json.RawMessage{}
			for _, k := range keyOrder {
				if data, err := json.Marshal(groups[k]); err == nil {
					in.ElementEnumValueIDs[k] = data
				}
			}
		}
	}
	modules := map[string]bool{}
	for _, mod := range reg.TopoOrder() {
		for _, imp := range reg.ImportsOf(mod) {
			target := imp.Module
			base := target.Path
			if i := strings.LastIndexByte(base, '/'); i >= 0 {
				base = base[i+1:]
			}
			name := strings.TrimSuffix(strings.TrimSuffix(base, ".fcc"), ".fcg")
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
	// unions their blob IDs into row Scripts and sorts+compacts
	// (V1 bundle.go:515, D5). Stock repeats them x3 instead -
	// intentional delta (matrix manifest-scripts-order).
	return in
}
