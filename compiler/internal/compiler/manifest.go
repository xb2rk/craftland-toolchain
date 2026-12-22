package compiler

// Deterministic bundle assembly, manifest rows and size validation.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"craftland/compiler/contract"
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/parallel"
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
	row        dependencyRow
	diag       string
}

type graphPlanItem struct {
	file     string
	fi       *syntax.FileIndex
	key      string
	hit      *l2GraphEntry
	hitGraph *wire.Msg
	job      int
	bg       *bind.BoundGraph
}

type l2PendingStore struct {
	key   string
	entry *l2GraphEntry
}

func generateBundleMode(idx *ProjectIndex, root string, bs *loader.BuiltinSymbol, e *loader.EditorSnapshot, roles map[uint64]operandRole, registry *dialect.Registry, debug bool, workers int) (*bundleBuilder, error) {
	return generateBundleModeContext(context.Background(), idx, root, bs, e, roles, registry, debug, workers, contract.BundleIdentity{}, nil)
}

func generateBundleModeContext(ctx context.Context, idx *ProjectIndex, root string, bs *loader.BuiltinSymbol, e *loader.EditorSnapshot, roles map[uint64]operandRole, registry *dialect.Registry, debug bool, workers int, identity contract.BundleIdentity, graphCache *l2GraphCache) (*bundleBuilder, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	project := *idx
	project.declarations = bind.NewDeclarationRegistry(&idx.ProjectIndex, bs, e)
	idx = &project
	profile := idx.profile
	start := profile.start()
	b := &bundleBuilder{
		editor: e, alloc: alloc.AllocateWithEditor(allocIndexOf(idx), e.Profile.Symbol.Seed, allocEditorOf(e)),
		graphs: map[string]*wire.Msg{}, assemblies: map[string]*wire.Msg{},
		graphBytes: map[string][]byte{}, assemblyBytes: map[string][]byte{},
		manifest: newManifest(), diagnostics: map[string]bool{},
		root: root, sourceDigests: map[string]string{},
	}
	profile.record("allocate", start)
	b.alloc.Debug = debug
	start = profile.start()
	witnesses, err := bind.ResolveElementEnums(bindIndexOf(idx), bs, e, registry)
	profile.record("probeEnum", start)
	if err != nil {
		b.diagnostics["element witness: "+err.Error()] = true
	}
	if err := b.alloc.SetElementWitnesses(witnesses); err != nil {
		return b, err
	}
	emit := &emitCtx{editor: b.editor, alloc: b.alloc, idx: idx, bs: bs, unresolved: b.diagnostics}
	modules := map[string]bool{}
	var elements = map[uint64]map[any]bool{}
	imports := map[string][]string{}
	for _, file := range idx.Order {
		if err := ctx.Err(); err != nil {
			return b, err
		}
		fi := idx.Files[file]
		b.sourceDigests[file] = fi.SourceDigest
		emit.file = file
		if fi.ParseErrs != 0 {
			b.diagnostics[file+":parse"] = true
			continue
		}
		for _, im := range idx.declarations.ProjectImportModules(file) {
			switch {
			case im.Module.Path != "" && im.Module.Origin == bind.ProjectDeclaration:
				gid, err := e.BlobID(im.Module.Path)
				if err != nil {
					return b, err
				}
				imports[file] = append(imports[file], gid)
			case im.Module.Path != "":
				modules[strings.TrimSuffix(im.Module.Path, ".fcc")] = true
			case im.Import.Target == pathBase(im.Import.Target):
				b.diagnostics[file+":unproved import:"+im.Import.Target] = true
			default:
				b.diagnostics[file+":unproved relative import:"+im.Import.Target] = true
			}
		}
		if asm := emitAssemblyForFile(fi, emit); asm != nil {
			bytes, err := encodeCandidate(asm, "Assembly")
			if err != nil {
				b.diagnostics[file+":"+err.Error()] = true
				continue
			}
			b.assemblies[file] = asm
			b.assemblyBytes[file] = bytes
		}
	}
	ids, err := assemblyBindings(b.assemblies)
	if err != nil {
		return b, err
	}
	if err := bindEditorIDs(ids, e); err != nil {
		return b, err
	}
	if err := bindAssemblyGenerics(b.assemblies, ids, bs); err != nil {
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
		b.manifest.ScriptDepend[id] = dependencyRow{Scripts: slices.Compact(edges)}
	}
	// Build the stable symbol/interface digest once. Logic-only graph body
	// edits keep this digest unchanged while changing only the edited graph's
	// source digest, so unchanged graphs can be served from L2.
	cacheDigest := ""
	if graphCache != nil {
		cacheDigest = l2InterfaceDigest(identity, e, roles, idx, b.alloc, b.assemblyBytes)
	}

	// First pass: list graph files with cache keys, load/decode/validate in
	// parallel, then restore cached derived-type metadata in canonical file
	// order. Misses are prepared/bound afterwards.
	phaseStart := profile.start()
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
		if graphCache != nil {
			item.key = l2GraphCacheKey(cacheDigest, file, fi.SourceDigest)
		}
		items = append(items, item)
	}
	if graphCache != nil && len(items) > 0 {
		lookupWorkers := min(max(1, workers), len(items))
		parallel.ForContext(ctx, lookupWorkers, len(items), func(_, i int) {
			item := &items[i]
			entry, ok := graphCache.load(item.key, item.file, item.fi.SourceDigest, cacheDigest)
			if !ok {
				return
			}
			if !b.alloc.ValidateL2Derived(entry.derived) {
				graphCache.reject(item.key)
				return
			}
			g, err := decodeL2GraphMessage(entry, item.file, e)
			if err != nil {
				graphCache.reject(item.key)
				return
			}
			item.hit = entry
			item.hitGraph = g
		})
		if err := ctx.Err(); err != nil {
			return b, err
		}
	}
	profile.record("graphCacheLookup", phaseStart)
	start = profile.start()
	for i := range items {
		item := &items[i]
		if item.hit == nil {
			continue
		}
		var inserted []string
		restored := true
		for _, t := range item.hit.derived {
			wasInserted, good := b.alloc.RestoreDerived(t)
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
				b.alloc.RollbackDerived(k)
			}
			graphCache.reject(item.key)
			item.hit = nil
			item.hitGraph = nil
		}
	}
	profile.record("graphCacheRestore", start)

	// Bind every graph file without a valid cache entry first. Binding
	// resolves names/scopes and records per-file facts but allocates no
	// derived type IDs, so the symbol phase below can assign IDs in canonical
	// file order before any lowering.
	phaseStart = profile.start()
	var jobs []graphBindJob
	for i := range items {
		item := &items[i]
		if item.hit != nil {
			continue
		}
		file, fi := item.file, item.fi
		tree := fi.GraphTree
		if tree == nil {
			start = profile.start()
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
			if err != nil {
				return b, err
			}
			if loader.DigestHex(data) != b.sourceDigests[file] {
				return b, fmt.Errorf("source changed while generating: %s", file)
			}
			profile.record("sourceRead", start)
			start = profile.start()
			var errs int
			tree, errs = parseSourceTree(string(data))
			profile.record("parseGraph", start)
			if errs != 0 {
				b.diagnostics[file+":parse"] = true
				continue
			}
		}
		item.job = len(jobs)
		jobs = append(jobs, graphBindJob{file: file, fi: fi, tree: tree})
	}
	bindResults := make([]*bind.BoundGraph, len(jobs))
	parallel.ForContext(ctx, workers, len(jobs), func(_, i int) {
		j := jobs[i]
		bindResults[i] = bind.BindGraphFile(j.fi, j.tree, b.alloc, b.editor, bs, bindIndexOf(idx))
	})
	if err := ctx.Err(); err != nil {
		return b, err
	}
	for i := range items {
		item := &items[i]
		if item.hit != nil {
			if b.alloc.FactsTable() != nil {
				b.alloc.FactsTable()[item.file] = item.hit.facts
			}
			continue
		}
		if item.job < 0 {
			continue
		}
		bg := bindResults[item.job]
		if bg == nil {
			b.diagnostics[item.file+":missing Graph message"] = true
			continue
		}
		item.bg = bg
		if b.alloc.FactsTable() != nil {
			b.alloc.FactsTable()[item.file] = bg.Facts
		}
	}
	profile.record("bindGraph", phaseStart)

	start = profile.start()
	for i := range items {
		item := &items[i]
		if item.hit != nil || item.bg == nil {
			continue
		}
		bind.ResolveBoundGraphTypes(item.bg, b.alloc, b.editor, bs, bindIndexOf(idx))
	}
	bind.PreInternAssemblyFieldTypes(bindIndexOf(idx), b.alloc, b.editor, bs)
	b.alloc.FreezeTypes()
	profile.record("resolveSymbols", start)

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
	workerProfiles := make([]*bundleProfile, lowerWorkers)
	for w := range workerProfiles {
		workerProfiles[w] = startBundleProfile()
	}
	lowerResults := make([]graphLowerResult, len(items))
	phaseStart = profile.start()
	parallel.ForContext(ctx, lowerWorkers, len(lowerIndices), func(worker, j int) {
		i := lowerIndices[j]
		bg := items[i].bg
		stats := workerProfiles[worker]
		t := stats.start()
		g := bind.LowerGraphFile(bg, b.alloc, b.editor, bs, bindIndexOf(idx))
		stats.record("bindLower", t)
		if ctx.Err() != nil {
			return
		}
		t = stats.start()
		graphBytes, err := encodeCandidate(g, "Graph")
		stats.record("preencode", t)
		if err != nil {
			lowerResults[i].diag = bg.File + ":" + err.Error()
			return
		}
		t = stats.start()
		row, err := d.graphRow(g, roles, e, b.alloc.FactsTable()[bg.File])
		stats.record("dependencies", t)
		if err != nil {
			lowerResults[i].diag = bg.File + ":" + err.Error()
			return
		}
		lowerResults[i] = graphLowerResult{g: g, graphBytes: graphBytes, row: row}
	})
	if profile != nil {
		profile.counts["lowerWorkers"] = lowerWorkers
		for _, stats := range workerProfiles {
			if stats != nil {
				profile.merge(stats)
			}
		}
	}
	profile.record("bindLowerWall", phaseStart)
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
		var row dependencyRow
		if item.hit != nil {
			g = item.hitGraph
			graphBytes = item.hit.graphBytes
			row = item.hit.row
		} else {
			if item.bg == nil {
				continue
			}
			bg := item.bg
			for diag := range bg.Unresolved {
				b.diagnostics[diag] = true
			}
			res := lowerResults[i]
			if res.diag != "" {
				b.diagnostics[res.diag] = true
				continue
			}
			g = res.g
			graphBytes = res.graphBytes
			row = res.row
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
		if f := b.alloc.FactsTable()[file]; f != nil {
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
				entry: &l2GraphEntry{
					file:            file,
					sourceDigest:    item.fi.SourceDigest,
					interfaceDigest: cacheDigest,
					graphBytes:      graphBytes,
					row:             row,
					facts:           item.bg.Facts,
					derived:         derived,
				},
			})
		}
	}
	if len(b.alloc.MissingTypes()) != 0 {
		for key := range b.alloc.MissingTypes() {
			b.diagnostics["unprepared type: "+key] = true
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
	for _, t := range b.alloc.DerivedTypes() {
		if err := ids.Bind(typeSpace, t.ID, "struct:"+t.Key); err != nil {
			return b, err
		}
	}
	if b.alloc.Exceeded {
		b.diagnostics["ID space exhausted"] = true
	}
	if err := b.validateGraphLinks(); err != nil {
		b.diagnostics["graph-link:"+err.Error()] = true
	}
	if graphCache != nil && len(pendingStores) > 0 && len(b.diagnostics) == 0 {
		storeStart := profile.start()
		storeWorkers := min(max(1, workers), len(pendingStores))
		parallel.ForContext(ctx, storeWorkers, len(pendingStores), func(_, i int) {
			p := pendingStores[i]
			graphCache.store(p.key, p.entry)
		})
		profile.record("graphCacheStore", storeStart)
		if err := ctx.Err(); err != nil {
			return b, err
		}
	}
	if profile != nil && graphCache != nil {
		stats := graphCache.stats()
		profile.counts["graphCacheHits"] = int(stats.Hits)
		profile.counts["graphCacheMisses"] = int(stats.Misses)
		profile.counts["graphCacheCorrupt"] = int(stats.Corrupt)
		profile.counts["graphCacheStores"] = int(stats.Stores)
	}
	b.bindings = ids
	return b, nil
}

func graphCacheKeyReady(key string) bool { return len(key) >= 2 }

func manifestImportTarget(file, target string, idx *ProjectIndex) string {
	name := localImportPath(file, target)
	if idx.Files[name] != nil {
		return name
	}
	return ""
}

func localImportPath(file, target string) string {
	local := strings.TrimPrefix(target, "./Assets/")
	if filepath.IsAbs(target) {
		return ""
	}
	if local == target {
		local = filepath.Join(filepath.Dir(file), target)
	}
	name := filepath.ToSlash(filepath.Clean(local))
	if !filepath.IsLocal(name) || name == "." {
		return ""
	}
	return name
}

// Across both stock corpora every static graph with a listener has a
// self export entry, including graphs that listen only to custom events.
// Instance graphs and static graphs without a listener have no self entry.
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

func propertyRows(m scriptManifest) []string {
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
func validatePropertyRows(m scriptManifest, d dependencyIndex) error {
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

func profileOperandRoles(p *generation.Context) map[string]operandRole {
	out := map[string]operandRole{}
	for name, role := range p.Roles() {
		out[name] = operandRole{Space: role.Space, Position: role.Position}
	}
	return out
}
