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

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/generation"
)

type graphBindJob struct {
	file string
	fi   *FileIndex
	tree *gnode
}

type graphLowerResult struct {
	g          *wire.Msg
	graphBytes []byte
	row        dependencyRow
	diag       string
}

func generateBundleMode(idx *ProjectIndex, root string, bs *builtinSymbol, e *editorSnapshot, roles map[uint64]operandRole, registry *dialect.Registry, debug bool, workers int) (*bundleBuilder, error) {
	return generateBundleModeContext(context.Background(), idx, root, bs, e, roles, registry, debug, workers)
}

func generateBundleModeContext(ctx context.Context, idx *ProjectIndex, root string, bs *builtinSymbol, e *editorSnapshot, roles map[uint64]operandRole, registry *dialect.Registry, debug bool, workers int) (*bundleBuilder, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	profile := idx.profile
	start := profile.start()
	b := &bundleBuilder{
		editor: e, alloc: allocateWithEditor(idx, e.profile.Symbol.Seed, e),
		graphs: map[string]*wire.Msg{}, assemblies: map[string]*wire.Msg{},
		graphBytes: map[string][]byte{}, assemblyBytes: map[string][]byte{},
		manifest: newManifest(), diagnostics: map[string]bool{},
		root: root, sourceDigests: map[string]string{},
	}
	profile.record("allocate", start)
	b.alloc.debug = debug
	start = profile.start()
	witnesses, err := resolveElementEnums(idx, bs, e, registry)
	profile.record("probeEnum", start)
	if err != nil {
		b.diagnostics["element witness: "+err.Error()] = true
	}
	b.alloc.elements = witnesses
	b.alloc.elementStorage = map[string]uint64{}
	for key, value := range witnesses {
		typ, _, _ := strings.Cut(key, ".")
		if previous := b.alloc.elementStorage[typ]; previous != 0 && previous != value.localType {
			return b, fmt.Errorf("inconsistent element storage type for %s", typ)
		}
		b.alloc.elementStorage[typ] = value.localType
	}
	emit := &emitCtx{alloc: b.alloc, idx: idx, bs: bs, unresolved: b.diagnostics}
	modules := map[string]bool{}
	var elements = map[uint64]map[any]bool{}
	imports := map[string][]string{}
	for _, file := range idx.Order {
		if err := ctx.Err(); err != nil {
			return b, err
		}
		fi := idx.Files[file]
		b.sourceDigests[file] = fi.sourceDigest
		emit.file = file
		if fi.ParseErrs != 0 {
			b.diagnostics[file+":parse"] = true
			continue
		}
		for _, im := range fi.Imports {
			if target := manifestImportTarget(file, im.Target, idx); target != "" {
				gid, err := e.blobID(target)
				if err != nil {
					return b, err
				}
				imports[file] = append(imports[file], gid)
			} else if im.Target == pathBase(im.Target) {
				if _, ok := bs.libraries[im.Target]; ok || im.Target == editorGenLibrary {
					modules[strings.TrimSuffix(im.Target, ".fcc")] = true
				} else if _, ok := e.files[im.Target]; ok {
					modules[strings.TrimSuffix(im.Target, ".fcc")] = true
				} else {
					b.diagnostics[file+":unproved import:"+im.Target] = true
				}
			} else {
				b.diagnostics[file+":unproved relative import:"+im.Target] = true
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
	if err := bs.bindPropertyNames(ids); err != nil {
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
		id, err := e.blobID(file)
		if err != nil {
			return b, err
		}
		edges := imports[file]
		slices.Sort(edges)
		b.manifest.ScriptDepend[id] = dependencyRow{Scripts: slices.Compact(edges)}
	}
	// Bind every graph file first. Binding resolves names/scopes and records
	// per-file facts but allocates no derived type IDs, so the symbol phase
	// below can assign IDs in canonical file order before any lowering.
	phaseStart := profile.start()
	var jobs []graphBindJob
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
		tree := fi.graphTree
		if tree == nil {
			start = profile.start()
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
			if err != nil {
				return b, err
			}
			if digestHex(data) != b.sourceDigests[file] {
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
		jobs = append(jobs, graphBindJob{file: file, fi: fi, tree: tree})
	}
	bindResults := make([]*boundGraph, len(jobs))
	parallelForContext(ctx, workers, len(jobs), func(_, i int) {
		j := jobs[i]
		bindResults[i] = bindGraphFile(j.fi, j.tree, b.alloc, bs, idx)
	})
	if err := ctx.Err(); err != nil {
		return b, err
	}
	var bound []*boundGraph
	for i, j := range jobs {
		bg := bindResults[i]
		if bg == nil {
			b.diagnostics[j.file+":missing Graph message"] = true
			continue
		}
		if b.alloc.facts != nil {
			b.alloc.facts[j.file] = bg.facts
		}
		bound = append(bound, bg)
	}
	profile.record("bindGraph", phaseStart)

	start = profile.start()
	for _, bg := range bound {
		resolveBoundGraphTypes(bg, b.alloc, bs, idx)
	}
	b.alloc.freezeTypes()
	profile.record("resolveSymbols", start)

	// Lowering runs after the type table is frozen, so workers only read
	// shared symbols and write file-local facts/unresolved maps. The main
	// goroutine later merges results in canonical bind order.
	lowerWorkers := min(max(1, workers), max(1, len(bound)))
	workerProfiles := make([]*bundleProfile, lowerWorkers)
	for w := range workerProfiles {
		workerProfiles[w] = startBundleProfile()
	}
	lowerResults := make([]graphLowerResult, len(bound))
	phaseStart = profile.start()
	parallelForContext(ctx, lowerWorkers, len(bound), func(worker, i int) {
		bg := bound[i]
		stats := workerProfiles[worker]
		t := stats.start()
		g := lowerGraphFile(bg, b.alloc, bs, idx)
		stats.record("bindLower", t)
		if ctx.Err() != nil {
			return
		}
		t = stats.start()
		graphBytes, err := encodeCandidate(g, "Graph")
		stats.record("preencode", t)
		if err != nil {
			lowerResults[i].diag = bg.file + ":" + err.Error()
			return
		}
		t = stats.start()
		row, err := d.graphRow(g, roles, e, b.alloc.facts[bg.file])
		stats.record("dependencies", t)
		if err != nil {
			lowerResults[i].diag = bg.file + ":" + err.Error()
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
	for i, bg := range bound {
		if err := ctx.Err(); err != nil {
			return b, err
		}
		file := bg.file
		for diag := range bg.unresolved {
			b.diagnostics[diag] = true
		}
		res := lowerResults[i]
		if res.diag != "" {
			b.diagnostics[res.diag] = true
			continue
		}
		g := res.g
		graphBytes := res.graphBytes
		row := res.row
		id, err := e.blobID(file)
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
		if f := b.alloc.facts[file]; f != nil {
			for kind, values := range f.elements {
				if elements[kind] == nil {
					elements[kind] = map[any]bool{}
				}
				for value := range values {
					elements[kind][value] = true
				}
			}
		}
	}
	if len(b.alloc.missingTypes) != 0 {
		for key := range b.alloc.missingTypes {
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
	for _, t := range b.alloc.derivedTypes() {
		if err := ids.bind(typeSpace, t.ID, "struct:"+t.Key); err != nil {
			return b, err
		}
	}
	if b.alloc.Exceeded {
		b.diagnostics["ID space exhausted"] = true
	}
	if err := b.validateGraphLinks(); err != nil {
		b.diagnostics["graph-link:"+err.Error()] = true
	}
	b.bindings = ids
	return b, nil
}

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
func needsForceExport(fi *FileIndex) bool {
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
	for name, role := range p.Profile.Roles {
		out[name] = operandRole{Space: role.Space, Position: role.Position}
	}
	return out
}
