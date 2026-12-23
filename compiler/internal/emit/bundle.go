package emit

// Deterministic bundle assembly, manifest rows and size validation.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/contract"
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/blobcodec"
	"craftland/compiler/internal/carrier"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/parallel"
	"craftland/compiler/internal/parser"
	"craftland/compiler/internal/syntax"
)

type graphBindJob struct {
	file string
	fi   *syntax.FileIndex
	tree *syntax.Node
}

type graphLowerResult struct {
	g          *wire.Msg
	graphBytes []byte
	row        DependencyRow
	diag       string
}

type graphPlanItem struct {
	file     string
	fi       *syntax.FileIndex
	key      string
	hit      *GraphCacheEntry
	hitGraph *wire.Msg
	job      int
	bg       *bind.BoundGraph
	// L2 digests computed once during planning and reused by the
	// parallel lookup and the store pass. Previously the same
	// asmDep+declDep hashes (including a recursive import-closure
	// walk) were recomputed three times per graph.
	cacheDigest string
}

type l2PendingStore struct {
	key   string
	entry *GraphCacheEntry
}

// L2 cache format versions (shared with the incremental store in
// internal/compiler until V2-5; single source here).
const (
	L2GraphCacheVersion = "fcg-l2-graph-v2"
	L2AllocatorVersion  = "stable-id-v1"
)

// GraphCacheEntry is the cache payload bundle assembly needs per
// graph; the incremental zone converts its stored form to/from it.
type GraphCacheEntry struct {
	File            string
	SourceDigest    string
	InterfaceDigest string
	GraphBytes      []byte
	Row             DependencyRow
	Facts           *alloc.Facts
	Derived         []alloc.DerivedType
}

// GraphCacheStats mirrors the incremental cache counters.
type GraphCacheStats struct {
	Hits, Misses, Corrupt, Stores int64
}

// GraphCache is the narrow graph-cache surface bundle assembly uses.
type GraphCache interface {
	LoadGraph(key, file, sourceDigest, interfaceDigest string) (*GraphCacheEntry, bool)
	RejectGraph(key string)
	StoreGraph(key string, entry *GraphCacheEntry) bool
	GraphStats() GraphCacheStats
}

// BundleInput carries everything bundle assembly needs. Index must
// already carry its declaration registry (pipeline installs it).
type BundleInput struct {
	Ctx        context.Context
	Index      *bind.Index
	Profile    *Profile
	Root       string
	BS         *loader.BuiltinSymbol
	Editor     *loader.EditorSnapshot
	Roles      map[uint64]generation.OperandRole
	Registry   *dialect.Registry
	Debug      bool
	Workers    int
	Identity   contract.BundleIdentity
	GraphCache GraphCache
	// Opcodes/Carriers are the generation tables from the dialect
	// descriptor. Zero values fall back to embedded defaults so
	// descriptor-less test harnesses keep compiling.
	Opcodes  bind.OpcodeTable
	Carriers *carrier.Registry
	// ReadSource optionally supplies source bytes (and digest) for a
	// graph whose parse tree was not retained by the index. The
	// pipeline passes its single-read source.Manager here; emit never
	// reads project files from disk itself. Nil is fail-closed: a
	// graph without a tree becomes a diagnostic, not a silent re-read.
	ReadSource func(rel string) (data []byte, digest string, ok bool)
}

// GenerateBundle assembles the full emitter bundle (assemblies,
// graphs, manifest rows) for one indexed project.
func GenerateBundle(in BundleInput) (*Builder, error) {
	ctx := in.Ctx
	idx := in.Index
	bs := in.BS
	e := in.Editor
	roles := in.Roles
	registry := in.Registry
	debug := in.Debug
	workers := in.Workers
	identity := in.Identity
	graphCache := in.GraphCache
	root := in.Root
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	profile := in.Profile
	start := profile.Start()
	b := &Builder{
		Editor: e, Alloc: alloc.AllocateWithEditor(alloc.Index{Files: idx.Files, Order: idx.Order}, e.Profile.Symbol.Seed, EditorAllocInput(e)),
		graphs: map[string]*wire.Msg{}, assemblies: map[string]*wire.Msg{},
		graphBytes: map[string][]byte{}, assemblyBytes: map[string][]byte{},
		manifest: newManifest(), Diagnostics: map[string]bool{},
		root: root, sourceDigests: map[string]string{},
		Opcodes: in.Opcodes,
	}
	profile.Record("allocate", start)
	b.Alloc.Debug = debug
	start = profile.Start()
	witnesses, err := bind.ResolveElementEnums(idx, bs, e, registry)
	profile.Record("probeEnum", start)
	if err != nil {
		b.Diagnostics["element witness: "+err.Error()] = true
	}
	if err := b.Alloc.SetElementWitnesses(witnesses); err != nil {
		return b, err
	}
	emit := &EmitCtx{Editor: b.Editor, Alloc: b.Alloc, Idx: idx, BS: bs, Unresolved: b.Diagnostics, Opcodes: in.Opcodes, Carriers: in.Carriers}
	modules := map[string]bool{}
	var elements = map[uint64]map[any]bool{}
	imports := map[string][]string{}
	moduleImports := map[string][]string{}
	projectImports := map[string][]string{}
	l2Unsafe := map[string]bool{}
	for _, file := range idx.Order {
		if err := ctx.Err(); err != nil {
			return b, err
		}
		fi := idx.Files[file]
		b.sourceDigests[file] = fi.SourceDigest
		emit.File = file
		emit.TypeOperands = map[*wire.Msg]uint64{}
		if fi.ParseErrs != 0 {
			b.Diagnostics[file+":parse"] = true
			continue
		}
		for _, im := range idx.Declarations.ProjectImportModules(file) {
			switch {
			case im.Module.Path != "" && im.Module.Origin == bind.ProjectDeclaration:
				gid, err := e.BlobID(im.Module.Path)
				if err != nil {
					return b, err
				}
				imports[file] = append(imports[file], gid)
				projectImports[file] = append(projectImports[file], im.Module.Path)
			case im.Module.Path != "":
				modules[strings.TrimSuffix(im.Module.Path, ".fcc")] = true
				moduleImports[file] = append(moduleImports[file], im.Module.Path)
			case im.Import.Target == pathBase(im.Import.Target):
				b.Diagnostics[file+":unproved import:"+im.Import.Target] = true
				l2Unsafe[file] = true
			default:
				b.Diagnostics[file+":unproved relative import:"+im.Import.Target] = true
				l2Unsafe[file] = true
			}
		}
		if asm := EmitAssemblyForFile(fi, emit); asm != nil {
			bytes, err := wire.EncodeCandidate(asm, "Assembly")
			if err != nil {
				b.Diagnostics[file+":"+err.Error()] = true
				continue
			}
			b.assemblies[file] = asm
			b.assemblyBytes[file] = bytes
			if len(emit.TypeOperands) > 0 {
				if b.TypeOperandPlans == nil {
					b.TypeOperandPlans = map[string]TypeOperandPlan{}
				}
				b.TypeOperandPlans[file] = TypeOperandPlan{Root: asm, Schema: "Assembly", Marks: emit.TypeOperands}
			}
		}
	}
	ids, err := bind.AssemblyBindings(b.assemblies)
	if err != nil {
		return b, err
	}
	if err := bind.BindEditorIDs(ids, e); err != nil {
		return b, err
	}
	if err := BindAssemblyGenerics(b.assemblies, ids, bs); err != nil {
		return b, err
	}
	if err := bind.BindBuiltinPropertyNames(bs, ids); err != nil {
		return b, err
	}
	d, err := buildDependencyIndex(b.assemblies, e, ids)
	if err != nil {
		return b, err
	}
	if len(modules) > 0 {
		for name := range modules {
			b.manifest.ModuleDepend = append(b.manifest.ModuleDepend, name)
		}
		slices.Sort(b.manifest.ModuleDepend)
	}
	for file := range b.assemblies {
		if len(imports[file]) == 0 {
			continue
		}
		id, err := e.BlobID(file)
		if err != nil {
			return b, err
		}
		edges := imports[file]
		slices.Sort(edges)
		b.manifest.ScriptDepend[id] = DependencyRow{Scripts: slices.Compact(edges)}
	}
	// Build stable digests once. Logic-only graph body edits keep this
	// unchanged while changing only the edited graph's source digest.
	// globalDigest captures env/identity (no decls). Per-graph dep digest
	// captures only imported assembly bytes + declaration signatures of the
	// graph's own file and transitively imported project files. Any global env
	// change misses (fail-closed); unrelated decl/assembly changes do not.
	globalDigest := ""
	if graphCache != nil {
		globalDigest = L2GlobalDigest(identity, e, roles, idx, b.Alloc)
	}

	// First pass: list graph files with cache keys, load/decode/validate in
	// parallel, then restore cached derived-type metadata in canonical file
	// order. Misses are prepared/bound afterwards.
	phaseStart := profile.Start()
	var items []graphPlanItem
	for _, file := range idx.Order {
		if err := ctx.Err(); err != nil {
			return b, err
		}
		if filepath.Ext(file) != ".fcg" {
			continue
		}
		fi := idx.Files[file]
		if fi.ParseErrs != 0 {
			continue
		}
		item := graphPlanItem{file: file, fi: fi, job: -1}
		if graphCache != nil && !l2Unsafe[file] {
			asmDep := L2AssemblyDepDigest(b.assemblyBytes, moduleImports[file])
			declDep := L2DeclDepDigest(idx, file, l2ProjectImportClosure(file, projectImports))
			item.cacheDigest = globalDigest + "\x00" + asmDep + "\x00" + declDep
			item.key = graphCacheKey(item.cacheDigest, file, fi.SourceDigest)
		}
		items = append(items, item)
	}
	if graphCache != nil && len(items) > 0 {
		lookupWorkers := min(max(1, workers), len(items))
		parallel.ForContext(ctx, lookupWorkers, len(items), func(_, i int) {
			item := &items[i]
			entry, ok := graphCache.LoadGraph(item.key, item.file, item.fi.SourceDigest, item.cacheDigest)
			if !ok {
				return
			}
			if !b.Alloc.ValidateL2Derived(entry.Derived) {
				graphCache.RejectGraph(item.key)
				return
			}
			g, err := decodeL2GraphMessage(entry, item.file, e)
			if err != nil {
				graphCache.RejectGraph(item.key)
				return
			}
			item.hit = entry
			item.hitGraph = g
		})
		if err := ctx.Err(); err != nil {
			return b, err
		}
	}
	profile.Record("graphCacheLookup", phaseStart)
	start = profile.Start()
	for i := range items {
		item := &items[i]
		if item.hit == nil {
			continue
		}
		var inserted []string
		restored := true
		for _, t := range item.hit.Derived {
			wasInserted, good := b.Alloc.RestoreDerived(t)
			if !good {
				restored = false
				break
			}
			if wasInserted {
				inserted = append(inserted, t.Key)
			}
		}
		if !restored {
			for _, k := range inserted {
				b.Alloc.RollbackDerived(k)
			}
			graphCache.RejectGraph(item.key)
			item.hit = nil
			item.hitGraph = nil
		}
	}
	profile.Record("graphCacheRestore", start)

	// Bind every graph file without a valid cache entry first. Binding
	// resolves names/scopes and records per-file facts but allocates no
	// derived type IDs, so the symbol phase below can assign IDs in canonical
	// file order before any lowering.
	phaseStart = profile.Start()
	var jobs []graphBindJob
	for i := range items {
		item := &items[i]
		if item.hit != nil {
			continue
		}
		file, fi := item.file, item.fi
		tree := fi.GraphTree
		if tree == nil {
			// The index normally retains graph trees (keepGraphs). If
			// it did not, fall back to the caller's single-read source
			// provider — never to a fresh disk read here, which would
			// silently re-read (and possibly disagree with) the bytes
			// the snapshot verified.
			if in.ReadSource == nil {
				b.Diagnostics[file+":missing-tree"] = true
				continue
			}
			start = profile.Start()
			data, digest, ok := in.ReadSource(file)
			if !ok {
				return b, fmt.Errorf("source missing from manager while generating: %s", file)
			}
			if digest != b.sourceDigests[file] {
				return b, fmt.Errorf("source changed while generating: %s", file)
			}
			profile.Record("sourceRead", start)
			start = profile.Start()
			var errs int
			tree, errs = parseSourceTree(string(data))
			profile.Record("parseGraph", start)
			if errs != 0 {
				b.Diagnostics[file+":parse"] = true
				continue
			}
		}
		item.job = len(jobs)
		jobs = append(jobs, graphBindJob{file: file, fi: fi, tree: tree})
	}
	bindResults := make([]*bind.BoundGraph, len(jobs))
	parallel.ForContext(ctx, workers, len(jobs), func(_, i int) {
		j := jobs[i]
		bindResults[i] = bind.BindGraphFile(j.fi, j.tree, b.Alloc, b.Editor, bs, idx)
	})
	if err := ctx.Err(); err != nil {
		return b, err
	}
	for i := range items {
		item := &items[i]
		if item.hit != nil {
			if b.Alloc.FactsTable() != nil {
				b.Alloc.FactsTable()[item.file] = item.hit.Facts
			}
			continue
		}
		if item.job < 0 {
			continue
		}
		bg := bindResults[item.job]
		if bg == nil {
			b.Diagnostics[item.file+":missing Graph message"] = true
			continue
		}
		bg.TypeOperands = map[*wire.Msg]uint64{}
		item.bg = bg
		if b.Alloc.FactsTable() != nil {
			b.Alloc.FactsTable()[item.file] = bg.Facts
		}
	}
	profile.Record("bindGraph", phaseStart)

	start = profile.Start()
	for i := range items {
		item := &items[i]
		if item.hit != nil || item.bg == nil {
			continue
		}
		bind.ResolveBoundGraphTypes(item.bg, b.Alloc, b.Editor, bs, idx)
	}
	bind.PreInternAssemblyFieldTypes(idx, b.Alloc, b.Editor, bs)
	b.Alloc.FreezeTypes()
	profile.Record("resolveSymbols", start)

	// Lowering runs after the type table is frozen, so workers only read
	// shared symbols and write file-local facts/unresolved maps. The main
	// goroutine later merges results in canonical ordering, mixing cached
	// hits and freshly lowered misses.
	var lowerIndices []int
	for i := range items {
		if items[i].hit == nil && items[i].bg != nil {
			lowerIndices = append(lowerIndices, i)
		}
	}
	lowerWorkers := min(max(1, workers), max(1, len(lowerIndices)))
	workerProfiles := make([]*Profile, lowerWorkers)
	for w := range workerProfiles {
		workerProfiles[w] = StartProfile()
	}
	lowerResults := make([]graphLowerResult, len(items))
	phaseStart = profile.Start()
	parallel.ForContext(ctx, lowerWorkers, len(lowerIndices), func(worker, j int) {
		i := lowerIndices[j]
		bg := items[i].bg
		stats := workerProfiles[worker]
		t := stats.Start()
		g := bind.LowerGraphFile(bg, b.Alloc, b.Editor, bs, idx)
		stats.Record("bindLower", t)
		if ctx.Err() != nil {
			return
		}
		t = stats.Start()
		graphBytes, err := wire.EncodeCandidate(g, "Graph")
		stats.Record("preencode", t)
		if err != nil {
			lowerResults[i].diag = bg.File + ":" + err.Error()
			return
		}
		t = stats.Start()
		row, err := d.graphRow(g, roles, e, b.Alloc.FactsTable()[bg.File])
		stats.Record("dependencies", t)
		if err != nil {
			lowerResults[i].diag = bg.File + ":" + err.Error()
			return
		}
		lowerResults[i] = graphLowerResult{g: g, graphBytes: graphBytes, row: row}
	})
	if profile != nil {
		profile.Counts["lowerWorkers"] = lowerWorkers
		for _, stats := range workerProfiles {
			if stats != nil {
				profile.Merge(stats)
			}
		}
	}
	profile.Record("bindLowerWall", phaseStart)
	if err := ctx.Err(); err != nil {
		return b, err
	}
	var pendingStores []l2PendingStore
	for i := range items {
		if err := ctx.Err(); err != nil {
			return b, err
		}
		item := &items[i]
		file := item.file
		var g *wire.Msg
		var graphBytes []byte
		var row DependencyRow
		if item.hit != nil {
			g = item.hitGraph
			graphBytes = item.hit.GraphBytes
			row = item.hit.Row
		} else {
			if item.bg == nil {
				continue
			}
			bg := item.bg
			for diag := range bg.Unresolved {
				b.Diagnostics[diag] = true
			}
			res := lowerResults[i]
			if res.diag != "" {
				b.Diagnostics[res.diag] = true
				continue
			}
			g = res.g
			graphBytes = res.graphBytes
			row = res.row
			if len(bg.TypeOperands) > 0 {
				if b.TypeOperandPlans == nil {
					b.TypeOperandPlans = map[string]TypeOperandPlan{}
				}
				b.TypeOperandPlans[file] = TypeOperandPlan{Root: g, Schema: "Graph", Marks: bg.TypeOperands}
			}
		}
		id, err := e.BlobID(file)
		if err != nil || wire.MsgStr(g, wire.GraphFieldID) != id {
			return b, fmt.Errorf("graph identity does not bind to path: %s", file)
		}
		if b.manifest.GraphID2Path[id] != "" {
			return b, fmt.Errorf("graph ID collision for %s", file)
		}
		b.manifest.GraphID2Path[id] = displayPath(file)
		if needsForceExport(idx.Files[file]) {
			b.manifest.ForceExportScripts[id] = []string{id}
		}
		row.Scripts = append(row.Scripts, imports[file]...)
		slices.Sort(row.Scripts)
		row.Scripts = slices.Compact(row.Scripts)
		if row.Scripts != nil || row.ComponentItems != nil || len(row.PartialPropItems) != 0 || row.EnumItems != nil || row.EventItems != nil {
			b.manifest.ScriptDepend[id] = row
		}
		b.graphs[file] = g
		b.graphBytes[file] = graphBytes
		if f := b.Alloc.FactsTable()[file]; f != nil {
			for kind, values := range f.Elements {
				if elements[kind] == nil {
					elements[kind] = map[any]bool{}
				}
				for value := range values {
					elements[kind][value] = true
				}
			}
		}
		if item.hit == nil && graphCache != nil && graphCacheKeyReady(item.key) && g != nil &&
			len(item.bg.Unresolved) == 0 && item.bg.Derived != nil {
			derived := make([]alloc.DerivedType, 0, len(item.bg.Derived))
			for _, t := range item.bg.Derived {
				derived = append(derived, t)
			}
			pendingStores = append(pendingStores, l2PendingStore{
				key: item.key,
				entry: &GraphCacheEntry{
					File:            file,
					SourceDigest:    item.fi.SourceDigest,
					InterfaceDigest: item.cacheDigest,
					GraphBytes:      graphBytes,
					Row:             row,
					Facts:           item.bg.Facts,
					Derived:         derived,
				},
			})
		}
	}
	if len(b.Alloc.MissingTypes()) != 0 {
		for key := range b.Alloc.MissingTypes() {
			b.Diagnostics["unprepared type: "+key] = true
		}
	}
	for kind, values := range elements {
		var ordered []any
		for v := range values {
			ordered = append(ordered, v)
		}
		slices.SortFunc(ordered, func(a, b any) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
		data, err := json.Marshal(ordered)
		if err != nil {
			return b, err
		}
		b.manifest.ElementEnumValueIDs[strconv.FormatUint(kind, 10)] = data
	}
	for _, t := range b.Alloc.DerivedTypes() {
		if err := ids.Bind(bind.TypeSpace, t.ID, "struct:"+t.Key); err != nil {
			return b, err
		}
	}
	if b.Alloc.Exceeded {
		b.Diagnostics["ID space exhausted"] = true
	}
	if err := b.validateGraphLinks(); err != nil {
		b.Diagnostics["graph-link:"+err.Error()] = true
	}
	if graphCache != nil && len(pendingStores) > 0 && len(b.Diagnostics) == 0 {
		storeStart := profile.Start()
		storeWorkers := min(max(1, workers), len(pendingStores))
		parallel.ForContext(ctx, storeWorkers, len(pendingStores), func(_, i int) {
			p := pendingStores[i]
			graphCache.StoreGraph(p.key, p.entry)
		})
		profile.Record("graphCacheStore", storeStart)
		if err := ctx.Err(); err != nil {
			return b, err
		}
	}
	if profile != nil && graphCache != nil {
		stats := graphCache.GraphStats()
		profile.Counts["graphCacheHits"] = int(stats.Hits)
		profile.Counts["graphCacheMisses"] = int(stats.Misses)
		profile.Counts["graphCacheCorrupt"] = int(stats.Corrupt)
		profile.Counts["graphCacheStores"] = int(stats.Stores)
	}
	b.bindings = ids
	return b, nil
}

func graphCacheKeyReady(key string) bool { return len(key) >= 2 }

func needsForceExport(fi *syntax.FileIndex) bool {
	for _, d := range fi.Decls {
		if d.Kind != "graph" || !d.IsStatic {
			continue
		}
		for _, m := range d.Members {
			if m.Kind == "event" {
				return true
			}
		}
	}
	return false
}

func propertyRows(m ScriptManifest) []string {
	var out []string
	for graph, row := range m.ScriptDepend {
		for owner, ps := range row.PartialPropItems {
			for _, id := range ps {
				out = append(out, fmt.Sprintf("%s:%s:%d", graph, owner, id))
			}
		}
	}
	slices.Sort(out)
	return out
}

// This verifier validates bound pairs independently of the emitter's type
// resolver. The manifest cannot switch a property to an unrelated owner.
func validatePropertyRows(m ScriptManifest, d dependencyIndex) error {
	for graph, row := range m.ScriptDepend {
		for owner, ps := range row.PartialPropItems {
			id, err := strconv.ParseUint(owner, 10, 64)
			if err != nil || strconv.FormatUint(id, 10) != owner {
				return fmt.Errorf("invalid property owner key %q", owner)
			}
			for _, prop := range ps {
				if edge, ok := d.props[prop]; !ok || edge.owner != id {
					return fmt.Errorf("%s: PropID %d does not belong to %d", graph, prop, id)
				}
			}
		}
	}
	return nil
}

func sameElementValues(a, b map[string]json.RawMessage) bool {
	if len(a) != len(b) {
		return false
	}
	for group, raw := range a {
		x, y := elementValueKeys(raw), elementValueKeys(b[group])
		if x == nil || y == nil || !slices.Equal(x, y) {
			return false
		}
	}
	return true
}

func elementValueKeys(raw json.RawMessage) []string {
	var values []json.RawMessage
	if json.Unmarshal(raw, &values) != nil || values == nil {
		return nil
	}
	result := make([]string, 0, len(values))
	for _, v := range values {
		var scalar any
		d := json.NewDecoder(bytes.NewReader(v))
		d.UseNumber()
		if err := d.Decode(&scalar); err != nil {
			return nil
		}
		switch scalar.(type) {
		case string, json.Number, bool:
		default:
			return nil
		}
		encoded, _ := json.Marshal(scalar)
		result = append(result, string(encoded))
	}
	slices.Sort(result)
	return result
}

func profileOperandRoles(p *generation.Context) map[string]generation.OperandRole {
	return p.Roles()
}

// editorAllocInput extracts the editor-derived allocation inputs.
func EditorAllocInput(e *loader.EditorSnapshot) *alloc.Editor {
	if e == nil {
		return nil
	}
	out := &alloc.Editor{Reserved: e.Reserved, TupleAssembly: e.Contract.TupleAssembly}
	if e.Profile != nil {
		out.Floor = e.Profile.Profile.Floor
	}
	return out
}

// L2GlobalDigest hashes environment inputs that can affect any graph:
// build identity, EditorGen/toolchain/profile, dialect features, operand roles,
// element witnesses, and ALL non-graph (.fcc/.fcgt) declaration signatures.
// Non-graph decls are treated as global (fail-closed) because graphs may
// reference them without explicit project-graph imports. Graph (.fcg) decls are
// handled per-graph via L2DeclDepDigest for dependency-precise invalidation.
func L2GlobalDigest(identity contract.BundleIdentity, e *loader.EditorSnapshot, roles map[uint64]generation.OperandRole,
	idx *bind.Index, alloc *alloc.Allocator) string {
	var w blobcodec.Writer
	w.PutString(L2GraphCacheVersion)
	w.PutString(L2AllocatorVersion)
	for _, s := range []string{
		identity.Producer, identity.ProducerVersion, identity.SchemaVersion, identity.ValidatorVersion,
		identity.DialectID, identity.CompilerHash, identity.LibrariesHash, identity.MirrorHash,
		identity.ProfileHash, identity.RegistryHash, identity.EditorStable, identity.EditorVolatile,
	} {
		w.PutString(s)
	}
	w.PutUvarint(identity.Seed)
	w.PutUvarint(identity.EffectiveSeed)
	w.PutBool(identity.Debug)
	w.PutBool(identity.Optimize)
	w.PutString(identity.EditorGenDigest)
	w.PutInt(identity.EditorGenFileCount)
	if e != nil {
		w.PutBool(e.Contract.TupleAssembly)
		w.PutBool(e.Contract.EnforcePlatform)
		w.PutBool(e.Contract.IndexedUpdate)
		for _, name := range blobcodec.SortedKeys(e.Files) {
			w.PutString(name)
			w.PutString(e.Files[name])
		}
	}
	if alloc != nil {
		w.PutUvarint(alloc.SeedEff)
		for _, key := range blobcodec.SortedKeys(alloc.ElementsTable()) {
			v := alloc.ElementsTable()[key]
			w.PutString(key)
			w.PutString(v.Name)
			w.PutUvarint(uint64(v.Integer))
			w.PutString(v.Str)
			w.PutBool(v.IsString)
			w.PutUvarint(v.LocalType)
		}
		for _, key := range blobcodec.SortedKeys(alloc.ElementStorageTable()) {
			w.PutString(key)
			w.PutUvarint(alloc.ElementStorageTable()[key])
		}
	}
	roleIDs := make([]uint64, 0, len(roles))
	for id := range roles {
		roleIDs = append(roleIDs, id)
	}
	sort.Slice(roleIDs, func(i, j int) bool { return roleIDs[i] < roleIDs[j] })
	for _, id := range roleIDs {
		role := roles[id]
		w.PutUvarint(id)
		w.PutString(role.Space)
		w.PutInt(role.Position)
	}
	// Include non-graph declarations globally (fail-closed).
	if idx != nil {
		for _, file := range idx.Order {
			if filepath.Ext(file) == ".fcg" {
				continue
			}
			fi := idx.Files[file]
			w.PutString(file)
			if fi == nil {
				w.PutBool(false)
				continue
			}
			w.PutBool(true)
			w.PutString(fi.Path)
			w.PutInt(fi.ParseErrs)
			w.PutCount(len(fi.Imports), fi.Imports == nil)
			for _, im := range fi.Imports {
				w.PutString(im.Alias)
				w.PutString(im.Target)
				w.PutString(im.Ident)
			}
			w.PutCount(len(fi.Decls), fi.Decls == nil)
			for _, d := range fi.Decls {
				w.PutString(d.Name)
				w.PutString(d.Kind)
				w.PutString(d.SigHash)
				w.PutString(d.TargetText)
				w.PutString(d.NominalBase)
				w.PutStringSlice(d.ComponentBases)
				w.PutStringSlice(d.AcceptedTypes)
				w.PutBool(d.NotNull)
				w.PutBool(d.IsStatic)
				w.PutString(d.Platform)
				w.PutString(d.ElementType)
				w.PutCount(len(d.Params), d.Params == nil)
				for _, p := range d.Params {
					w.PutString(p.Name)
					w.PutString(p.Type)
					w.PutBool(p.IsOut)
					w.PutInt(p.Line)
					w.PutInt(p.Col)
				}
				w.PutCount(len(d.Members), d.Members == nil)
				for _, m := range d.Members {
					w.PutString(m.Name)
					w.PutString(m.Kind)
					w.PutString(m.SigHash)
					w.PutString(m.InitHash)
					w.PutString(m.InitText)
					w.PutString(m.TypeText)
					w.PutString(m.Result)
					w.PutString(m.Owner)
					w.PutBool(m.IsAsync)
					w.PutBool(m.ReadOnly)
					w.PutString(m.Platform)
					w.PutInt(m.Line)
					w.PutInt(m.Col)
					w.PutCount(len(m.Params), m.Params == nil)
					for _, p := range m.Params {
						w.PutString(p.Name)
						w.PutString(p.Type)
						w.PutBool(p.IsOut)
						w.PutInt(p.Line)
						w.PutInt(p.Col)
					}
				}
			}
		}
	}
	sum := sha256.Sum256(w.Buf)
	return hex.EncodeToString(sum[:])
}

// L2AssemblyDepDigest hashes the assembly bytes of the named modules imported
// by a graph. Only these assemblies can affect that graph's lowering; unrelated
// assembly edits must not invalidate the graph.
func L2AssemblyDepDigest(assemblyBytes map[string][]byte, names []string) string {
	if len(names) == 0 {
		return ""
	}
	uniq := map[string]bool{}
	for _, n := range names {
		if n != "" {
			uniq[n] = true
		}
	}
	if len(uniq) == 0 {
		return ""
	}
	keys := blobcodec.SortedKeys(uniq)
	var w blobcodec.Writer
	for _, name := range keys {
		w.PutString(name)
		b := assemblyBytes[name]
		sum := sha256.Sum256(b)
		w.PutString(hex.EncodeToString(sum[:]))
	}
	h := sha256.Sum256(w.Buf)
	return hex.EncodeToString(h[:])
}

func l2ProjectImportClosure(file string, projectImports map[string][]string) []string {
	seen := map[string]bool{}
	var walk func(string)
	walk = func(cur string) {
		for _, dep := range projectImports[cur] {
			if dep == "" || seen[dep] {
				continue
			}
			seen[dep] = true
			walk(dep)
		}
	}
	walk(file)
	return blobcodec.SortedKeys(seen)
}

// L2DeclDepDigest hashes declaration signatures for a graph's own file and its
// transitively imported project files. This is dependency-precise at file-import
// granularity (fail-closed on env/unknown-global changes by L2GlobalDigest).
func L2DeclDepDigest(idx *bind.Index, file string, projectImports []string) string {
	if idx == nil {
		return ""
	}
	uniq := map[string]bool{file: true}
	for _, p := range projectImports {
		if p != "" {
			uniq[p] = true
		}
	}
	keys := blobcodec.SortedKeys(uniq)
	var w blobcodec.Writer
	for _, name := range keys {
		fi := idx.Files[name]
		w.PutString(name)
		if fi == nil {
			w.PutBool(false)
			continue
		}
		w.PutBool(true)
		w.PutInt(fi.ParseErrs)
		w.PutCount(len(fi.Imports), fi.Imports == nil)
		for _, im := range fi.Imports {
			w.PutString(im.Alias)
			w.PutString(im.Target)
			w.PutString(im.Ident)
		}
		w.PutCount(len(fi.Decls), fi.Decls == nil)
		for _, d := range fi.Decls {
			w.PutString(d.Name)
			w.PutString(d.Kind)
			w.PutString(d.SigHash)
			w.PutString(d.TargetText)
			w.PutString(d.NominalBase)
			w.PutStringSlice(d.ComponentBases)
			w.PutStringSlice(d.AcceptedTypes)
			w.PutBool(d.NotNull)
			w.PutBool(d.IsStatic)
			w.PutString(d.Platform)
			w.PutString(d.ElementType)
			w.PutCount(len(d.Params), d.Params == nil)
			for _, p := range d.Params {
				w.PutString(p.Name)
				w.PutString(p.Type)
				w.PutBool(p.IsOut)
				w.PutInt(p.Line)
				w.PutInt(p.Col)
			}
			w.PutCount(len(d.Members), d.Members == nil)
			for _, m := range d.Members {
				w.PutString(m.Name)
				w.PutString(m.Kind)
				w.PutString(m.SigHash)
				// BodyHash excluded (logic-only).
				w.PutString(m.InitHash)
				w.PutString(m.InitText)
				w.PutString(m.TypeText)
				w.PutString(m.Result)
				w.PutString(m.Owner)
				w.PutBool(m.IsAsync)
				w.PutBool(m.ReadOnly)
				w.PutString(m.Platform)
				w.PutInt(m.Line)
				w.PutInt(m.Col)
				w.PutCount(len(m.Params), m.Params == nil)
				for _, p := range m.Params {
					w.PutString(p.Name)
					w.PutString(p.Type)
					w.PutBool(p.IsOut)
					w.PutInt(p.Line)
					w.PutInt(p.Col)
				}
			}
		}
	}
	sum := sha256.Sum256(w.Buf)
	return hex.EncodeToString(sum[:])
}

// L2AllDeclDigest hashes all declaration signatures/imports in deterministic order.
// Used by conservative full-project digest.
func L2AllDeclDigest(idx *bind.Index) string {
	if idx == nil {
		return ""
	}
	var w blobcodec.Writer
	for _, file := range idx.Order {
		fi := idx.Files[file]
		w.PutString(file)
		if fi == nil {
			w.PutBool(false)
			continue
		}
		w.PutBool(true)
		w.PutString(fi.Path)
		w.PutInt(fi.ParseErrs)
		w.PutCount(len(fi.Imports), fi.Imports == nil)
		for _, im := range fi.Imports {
			w.PutString(im.Alias)
			w.PutString(im.Target)
			w.PutString(im.Ident)
		}
		w.PutCount(len(fi.Decls), fi.Decls == nil)
		for _, d := range fi.Decls {
			w.PutString(d.Name)
			w.PutString(d.Kind)
			w.PutString(d.SigHash)
			w.PutString(d.TargetText)
			w.PutString(d.NominalBase)
			w.PutStringSlice(d.ComponentBases)
			w.PutStringSlice(d.AcceptedTypes)
			w.PutBool(d.NotNull)
			w.PutBool(d.IsStatic)
			w.PutString(d.Platform)
			w.PutString(d.ElementType)
			w.PutCount(len(d.Params), d.Params == nil)
			for _, p := range d.Params {
				w.PutString(p.Name)
				w.PutString(p.Type)
				w.PutBool(p.IsOut)
				w.PutInt(p.Line)
				w.PutInt(p.Col)
			}
			w.PutCount(len(d.Members), d.Members == nil)
			for _, m := range d.Members {
				w.PutString(m.Name)
				w.PutString(m.Kind)
				w.PutString(m.SigHash)
				w.PutString(m.InitHash)
				w.PutString(m.InitText)
				w.PutString(m.TypeText)
				w.PutString(m.Result)
				w.PutString(m.Owner)
				w.PutBool(m.IsAsync)
				w.PutBool(m.ReadOnly)
				w.PutString(m.Platform)
				w.PutInt(m.Line)
				w.PutInt(m.Col)
				w.PutCount(len(m.Params), m.Params == nil)
				for _, p := range m.Params {
					w.PutString(p.Name)
					w.PutString(p.Type)
					w.PutBool(p.IsOut)
					w.PutInt(p.Line)
					w.PutInt(p.Col)
				}
			}
		}
	}
	sum := sha256.Sum256(w.Buf)
	return hex.EncodeToString(sum[:])
}

// L2InterfaceDigest hashes every input other than graph bodies that can
// affect lowering of an unchanged graph. It is the conservative full-project
// digest (global env + all decls + all assembly bytes) used by tests/diagnostics.
func L2InterfaceDigest(identity contract.BundleIdentity, e *loader.EditorSnapshot, roles map[uint64]generation.OperandRole,
	idx *bind.Index, alloc *alloc.Allocator, assemblyBytes map[string][]byte) string {
	global := L2GlobalDigest(identity, e, roles, idx, alloc)
	names := blobcodec.SortedKeys(assemblyBytes)
	return global + "\x00" + L2AllDeclDigest(idx) + "\x00" + L2AssemblyDepDigest(assemblyBytes, names)
}

// decodeL2GraphMessage decodes a cached canonical graph blob and verifies
// that it still carries the expected graph registration identity.
func decodeL2GraphMessage(entry *GraphCacheEntry, file string, e *loader.EditorSnapshot) (*wire.Msg, error) {
	if entry == nil || len(entry.GraphBytes) == 0 {
		return nil, errors.New("empty cached graph")
	}
	g := wire.DecodeMsg(entry.GraphBytes, "Graph")
	if g == nil || len(g.U) != 0 {
		return nil, errors.New("invalid cached graph message")
	}
	want, err := e.BlobID(file)
	if err != nil {
		return nil, err
	}
	if got := wire.MsgStr(g, wire.GraphFieldID); got == "" || got != want {
		return nil, errors.New("cached graph identity mismatch")
	}
	return g, nil
}

// parseSourceTree parses one source with a throwaway recognizer
// (bundle assembly re-reads graph sources for binding).
func parseSourceTree(src string) (*syntax.Node, int) {
	var sp parser.HandSource
	return sp.Parse(src)
}

func pathBase(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return p
	}
	return p[i+1:]
}

// graphCacheKey derives the L2 entry key for one graph.
func graphCacheKey(interfaceDigest, file, sourceDigest string) string {
	return blobcodec.DiskCacheKey(L2GraphCacheVersion, L2AllocatorVersion, interfaceDigest, file, sourceDigest)
}
