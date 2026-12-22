package compiler

// Canonical (ID-independent) output parity between the stock compiler's output
// tree and an emitter bundle. Stock allocates symbol IDs independently on every
// run, so parity is defined at the canonical name/owner level rather than byte
// equality. The comparator never mutates either side.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/contract"
	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// ParityRequest identifies one stock output directory and one emitter bundle
// file map to compare. All paths must be absolute.
type ParityRequest struct {
	AssetsDir    string
	EditorGenDir string
	CompilerPath string
	ToolchainDir string
	StockDir     string
	EmitterFiles map[string][]byte
	Debug        bool // use the bundle's debug mode when projecting witness paths
	// Inputs pins the source for comparison. A matching SourceIndex may come
	// from the successful compile in this invocation. On a bundle cache hit,
	// the comparator can index the pinned inputs through the parse cache.
	Inputs        *contract.PreparedInputs
	SourceIndex   *ParitySourceIndex
	SourceOptions contract.CompileOptions
}

// ParitySourceIndex holds only raw syntax and declarations. It is scoped to
// one prepared generation and holds no emitter IDs, bindings or witnesses.
type ParitySourceIndex struct {
	index     *ProjectIndex
	identity  contract.BundleIdentity
	assetsDir string
}

func (req ParityRequest) projectIndex() (*ProjectIndex, error) {
	if req.Inputs == nil {
		if req.SourceIndex != nil {
			return nil, fmt.Errorf("reusing a parity source index requires prepared inputs")
		}
		return buildProjectIndex(req.AssetsDir, true, nil, 1)
	}
	in := *req.Inputs
	if in.AssetsDir != req.AssetsDir || in.EditorGenDir != req.EditorGenDir || in.CompilerPath != req.CompilerPath || in.ToolchainDir != req.ToolchainDir || in.Debug != req.Debug {
		return nil, fmt.Errorf("parity paths or debug mode differ from prepared inputs")
	}
	if source := req.SourceIndex; source != nil {
		if source.identity != in.Identity(contract.GeneratorName, contract.GeneratorVersion, contract.ValidatorVersion) || source.assetsDir != in.AssetsDir {
			return nil, fmt.Errorf("parity source index belongs to another snapshot")
		}
		return source.index, nil
	}
	return indexPreparedSources(context.Background(), in, nil, req.SourceOptions.Workers, openParseCache(req.SourceOptions.ParseCacheDir))
}

// ParityReport is the canonical parity verdict. The report lists every
// differing item so callers can fail with detail or log a bounded sample.
type ParityReport struct {
	StockFiles     int      `json:"stockFiles"`
	EmitterFiles   int      `json:"emitterFiles"`
	MissingStock   []string `json:"missingStock,omitempty"`   // emitter files absent from stock output
	MissingEmitter []string `json:"missingEmitter,omitempty"` // stock files absent from emitter bundle
	AssemblyDiffs  []string `json:"assemblyDiffs,omitempty"`
	GraphDiffs     []string `json:"graphDiffs,omitempty"`
	ManifestDiffs  []string `json:"manifestDiffs,omitempty"`
	BindingDiffs   []string `json:"bindingDiffs,omitempty"`
}

// TotalDiff returns the number of differing items across every category.
func (r ParityReport) TotalDiff() int {
	return len(r.MissingStock) + len(r.MissingEmitter) + len(r.AssemblyDiffs) +
		len(r.GraphDiffs) + len(r.ManifestDiffs) + len(r.BindingDiffs)
}

// Equal reports whether every parity category matched.
func (r ParityReport) Equal() bool { return r.TotalDiff() == 0 }

// Summary renders a compact human-readable verdict for test failures and logs.
func (r ParityReport) Summary() string {
	if r.Equal() {
		return fmt.Sprintf("equal (stock=%d emitter=%d files)", r.StockFiles, r.EmitterFiles)
	}
	var parts []string
	add := func(label string, items []string) {
		if len(items) == 0 {
			return
		}
		parts = append(parts, fmt.Sprintf("%s=%d %v", label, len(items), items))
	}
	add("missingStock", r.MissingStock)
	add("missingEmitter", r.MissingEmitter)
	add("assemblies", r.AssemblyDiffs)
	add("graphs", r.GraphDiffs)
	add("manifest", r.ManifestDiffs)
	add("bindings", r.BindingDiffs)
	return fmt.Sprintf("diff (stock=%d emitter=%d files): %s", r.StockFiles, r.EmitterFiles, strings.Join(parts, "; "))
}

// CompareOutputs compares the stock output directory with the emitter bundle
// using canonical (name/owner-level) parity. It never runs the stock compiler
// and never writes either side.
func CompareOutputs(req ParityRequest) (ParityReport, error) {
	var rep ParityReport
	entries, err := os.ReadDir(req.StockDir)
	if err != nil {
		return rep, fmt.Errorf("stock output %s: %w", req.StockDir, err)
	}
	stockNames := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		stockNames = append(stockNames, entry.Name())
	}
	slices.Sort(stockNames)
	stockSet := make(map[string]bool, len(stockNames))
	for _, name := range stockNames {
		stockSet[name] = true
	}
	rep.StockFiles = len(stockNames)
	rep.EmitterFiles = len(req.EmitterFiles)
	for _, name := range stockNames {
		if _, ok := req.EmitterFiles[name]; !ok {
			rep.MissingEmitter = append(rep.MissingEmitter, name)
		}
	}
	for name := range req.EmitterFiles {
		if !stockSet[name] {
			rep.MissingStock = append(rep.MissingStock, name)
		}
	}
	slices.Sort(rep.MissingStock)

	readStock := func(name string) ([]byte, error) {
		data, err := os.ReadFile(filepath.Join(req.StockDir, name))
		if err != nil {
			return nil, fmt.Errorf("stock output %s: %w", name, err)
		}
		return data, nil
	}

	// Assemblies keyed by source-relative path.
	stockAsms := map[string]*wire.Msg{}
	for _, name := range stockNames {
		if !strings.HasSuffix(name, ".fccb") {
			continue
		}
		data, err := readStock(name)
		if err != nil {
			return rep, err
		}
		asm, err := decodeAssembly(data)
		if err != nil {
			return rep, fmt.Errorf("stock assembly %s: %w", name, err)
		}
		key := sourceKeyFromDisplay(wire.MsgStr(asm, 5))
		if key == "" || stockAsms[key] != nil {
			return rep, fmt.Errorf("invalid stock assembly path %q in %s", key, name)
		}
		stockAsms[key] = asm
	}
	candAsms := map[string]*wire.Msg{}
	for name, data := range req.EmitterFiles {
		if !strings.HasSuffix(name, ".fccb") {
			continue
		}
		asm, err := decodeAssembly(data)
		if err != nil {
			rep.AssemblyDiffs = append(rep.AssemblyDiffs, name+": "+err.Error())
			continue
		}
		key := sourceKeyFromDisplay(wire.MsgStr(asm, 5))
		if key == "" || candAsms[key] != nil {
			rep.AssemblyDiffs = append(rep.AssemblyDiffs, fmt.Sprintf("%s: invalid source path %q", name, key))
			continue
		}
		candAsms[key] = asm
	}

	// Manifests.
	stockManifestData, err := readStock(emit.ScriptManifestFileName)
	if err != nil {
		return rep, err
	}
	stockManifest, err := parseScriptManifest(stockManifestData)
	if err != nil {
		return rep, fmt.Errorf("stock manifest: %w", err)
	}
	var candManifest emit.ScriptManifest
	haveCandManifest := false
	if data, ok := req.EmitterFiles[emit.ScriptManifestFileName]; !ok {
		rep.ManifestDiffs = append(rep.ManifestDiffs, emit.ScriptManifestFileName+": missing")
	} else if m, err := parseScriptManifest(data); err != nil {
		rep.ManifestDiffs = append(rep.ManifestDiffs, emit.ScriptManifestFileName+": "+err.Error())
	} else {
		candManifest = m
		haveCandManifest = true
	}

	// Graphs keyed by source-relative path through the manifest.
	stockGraphs := map[string]*wire.Msg{}
	for id, rel := range stockManifest.GraphID2Path {
		key := sourceKeyFromDisplay(rel)
		if key == "" || stockGraphs[key] != nil {
			return rep, fmt.Errorf("invalid stock graph path %q (%s)", rel, id)
		}
		data, err := readStock(id)
		if err != nil {
			return rep, err
		}
		graph, err := decodeGraph(data)
		if err != nil {
			return rep, fmt.Errorf("stock graph %s (%s): %w", key, id, err)
		}
		stockGraphs[key] = graph
	}
	candGraphs := map[string]*wire.Msg{}
	if haveCandManifest {
		for id, rel := range candManifest.GraphID2Path {
			key := sourceKeyFromDisplay(rel)
			if key == "" || candGraphs[key] != nil {
				rep.GraphDiffs = append(rep.GraphDiffs, fmt.Sprintf("invalid graph path %q (%s)", rel, id))
				continue
			}
			data, ok := req.EmitterFiles[id]
			if !ok {
				rep.GraphDiffs = append(rep.GraphDiffs, fmt.Sprintf("%s: missing blob %s", key, id))
				continue
			}
			graph, err := decodeGraph(data)
			if err != nil {
				rep.GraphDiffs = append(rep.GraphDiffs, fmt.Sprintf("%s: %s: %v", key, id, err))
				continue
			}
			candGraphs[key] = graph
		}
	}

	// Bindings shared by the canonical comparator. Each side resolves its own
	// allocated IDs before comparison.
	editor, err := readEditorSnapshot(req.CompilerPath, req.EditorGenDir)
	if err != nil {
		return rep, fmt.Errorf("editor snapshot: %w", err)
	}
	bs, err := emit.LoadBuiltinSymbol(filepath.Join(req.ToolchainDir, "BuiltinSymbol.json"))
	if err != nil {
		return rep, fmt.Errorf("builtin Symbol: %w", err)
	}
	if err := loader.LoadCallables(req.ToolchainDir, bs); err != nil {
		return rep, fmt.Errorf("callables: %w", err)
	}
	roles, err := builtinOperandRoles(bs, editor.Profile.Roles())
	if err != nil {
		return rep, fmt.Errorf("operand roles: %w", err)
	}
	source, err := req.projectIndex()
	if err != nil {
		return rep, fmt.Errorf("project index: %w", err)
	}
	project := *source
	idx := &project
	idx.declarations = bind.NewDeclarationRegistry(&idx.ProjectIndex, bs, editor)
	stockIDs, err := bind.AssemblyBindings(stockAsms)
	if err != nil {
		return rep, fmt.Errorf("stock bindings: %w", err)
	}
	candIDs, err := bind.AssemblyBindings(candAsms)
	if err != nil {
		return rep, fmt.Errorf("emitter bindings: %w", err)
	}
	bindSide := func(side string, ids bindings, asms, graphs map[string]*wire.Msg) error {
		if err := bind.BindEditorIDs(ids, editor); err != nil {
			return fmt.Errorf("%s editor bindings: %w", side, err)
		}
		if err := emit.BindAssemblyGenerics(asms, ids, bs); err != nil {
			return fmt.Errorf("%s generic bindings: %w", side, err)
		}
		if err := bindEventTypes(&idx.ProjectIndex, asms, ids, editor.Profile.Symbol.Seed); err != nil {
			return fmt.Errorf("%s event type bindings: %w", side, err)
		}
		if err := bind.BindBuiltinPropertyNames(bs, ids); err != nil {
			return fmt.Errorf("%s property bindings: %w", side, err)
		}
		if err := bind.BindStockReceiverTypes(graphs, ids, editor.Profile.Symbol.Seed); err != nil {
			return fmt.Errorf("%s receiver witness: %w", side, err)
		}
		if err := bind.BindStockReturnTypes(graphs, bindIndexOf(idx), bs, editor, ids); err != nil {
			return fmt.Errorf("%s return-type witness: %w", side, err)
		}
		if err := bindAssemblyFieldTypes(asms, idx, bs, ids); err != nil {
			return fmt.Errorf("%s assembly-field witness: %w", side, err)
		}
		return nil
	}
	if err := bindSide("stock", stockIDs, stockAsms, stockGraphs); err != nil {
		return rep, err
	}
	if err := bindSide("emitter", candIDs, candAsms, candGraphs); err != nil {
		return rep, err
	}
	plans, refs, err := typeOperandPlans(idx, bs, editor, req.Debug)
	if err != nil {
		return rep, fmt.Errorf("typeof witness: %w", err)
	}
	stockTypes, candidateTypes := newTypeOperandBindings(stockIDs), newTypeOperandBindings(candIDs)
	for _, file := range paritySortedKeys(plans) {
		plan := plans[file]
		stockRoot, candidateRoot := stockGraphs[file], candGraphs[file]
		if plan.schema == "Assembly" {
			stockRoot, candidateRoot = stockAsms[file], candAsms[file]
		}
		if stockRoot != nil {
			if err := stockTypes.bind(stockRoot, plan, refs, editor, false); err != nil {
				rep.BindingDiffs = append(rep.BindingDiffs, fmt.Sprintf("%s: stock typeof witness: %v", file, err))
			}
		}
		if candidateRoot != nil {
			if err := candidateTypes.bind(candidateRoot, plan, refs, editor, true); err != nil {
				rep.BindingDiffs = append(rep.BindingDiffs, fmt.Sprintf("%s: emitter typeof witness: %v", file, err))
			}
		}
	}

	// Bind unbound FuncCaller.ReturnType IDs when op+name maps 1:1 in graph pair.
	for _, key := range paritySortedKeys(stockGraphs) {
		if gm, ok := candGraphs[key]; ok {
			bindReturnTypesByCallOp(stockGraphs[key], gm, stockIDs, candIDs)
		}
	}
	// Bind DefLocalVar type IDs by local var name within same function (S1).
	for _, key := range paritySortedKeys(stockGraphs) {
		if gm, ok := candGraphs[key]; ok {
			bindLocalVarTypeIDs(stockGraphs[key], gm, stockIDs, candIDs)
		}
	}

	// Canonical assembly parity, including owner/PropID bindings.
	wantCan := canonicalizer{ids: stockIDs, roles: roles, typeOperands: stockTypes.marks, unproven: map[string]bool{}}
	gotCan := canonicalizer{ids: candIDs, roles: roles, typeOperands: candidateTypes.marks, unproven: map[string]bool{}}
	for _, key := range paritySortedKeys(stockAsms) {
		cm, ok := candAsms[key]
		if !ok {
			rep.AssemblyDiffs = append(rep.AssemblyDiffs, "missing in emitter: "+key)
			continue
		}
		wantKey, err := wantCan.key(stockAsms[key], "Assembly", "")
		if err != nil {
			return rep, fmt.Errorf("canonical stock assembly %s: %w", key, err)
		}
		gotKey, err := gotCan.key(cm, "Assembly", "")
		if err != nil {
			rep.AssemblyDiffs = append(rep.AssemblyDiffs, key+": "+err.Error())
			continue
		}
		if !bytes.Equal(gotKey, wantKey) {
			rep.AssemblyDiffs = append(rep.AssemblyDiffs, key)
		}
	}
	for _, key := range paritySortedKeys(candAsms) {
		if _, ok := stockAsms[key]; !ok {
			rep.AssemblyDiffs = append(rep.AssemblyDiffs, "extra in emitter: "+key)
		}
	}
	if !maps.Equal(bindingNameSet(stockIDs[propSpace]), bindingNameSet(candIDs[propSpace])) {
		rep.BindingDiffs = append(rep.BindingDiffs, "owner/property names differ")
	}

	// Canonical graph parity.
	for _, key := range paritySortedKeys(stockGraphs) {
		gm, ok := candGraphs[key]
		if !ok {
			rep.GraphDiffs = append(rep.GraphDiffs, "missing in emitter: "+key)
			continue
		}
		wantKey, err := wantCan.key(stockGraphs[key], "Graph", "")
		if err != nil {
			return rep, fmt.Errorf("canonical stock graph %s: %w", key, err)
		}
		gotKey, err := gotCan.key(gm, "Graph", "")
		if err != nil {
			rep.GraphDiffs = append(rep.GraphDiffs, key+": "+err.Error())
			continue
		}
		if !bytes.Equal(gotKey, wantKey) {
			rep.GraphDiffs = append(rep.GraphDiffs, key)
		}
	}
	for _, key := range paritySortedKeys(candGraphs) {
		if _, ok := stockGraphs[key]; !ok {
			rep.GraphDiffs = append(rep.GraphDiffs, "extra in emitter: "+key)
		}
	}
	if len(wantCan.unproven) != 0 || len(gotCan.unproven) != 0 {
		rep.BindingDiffs = append(rep.BindingDiffs,
			fmt.Sprintf("unproven generation operands: stock=%d emitter=%d", len(wantCan.unproven), len(gotCan.unproven)))
	}

	// Manifest dependency rows canonical parity (ignoring duplicate script
	// spellings and null-vs-empty containers).
	if haveCandManifest {
		wantRows, err := canonicalManifestRows(stockManifest, stockIDs)
		if err != nil {
			return rep, fmt.Errorf("stock manifest rows: %w", err)
		}
		gotRows, err := canonicalManifestRows(candManifest, candIDs)
		if err != nil {
			rep.ManifestDiffs = append(rep.ManifestDiffs, "rows: "+err.Error())
		} else {
			for _, key := range paritySortedKeys(wantRows) {
				got, ok := gotRows[key]
				if !ok {
					rep.ManifestDiffs = append(rep.ManifestDiffs, "row missing in emitter: "+key)
					continue
				}
				if !reflect.DeepEqual(got, wantRows[key]) {
					rep.ManifestDiffs = append(rep.ManifestDiffs, key)
				}
			}
			for _, key := range paritySortedKeys(gotRows) {
				if _, ok := wantRows[key]; !ok {
					rep.ManifestDiffs = append(rep.ManifestDiffs, "row extra in emitter: "+key)
				}
			}
		}
		if !slices.Equal(sortedStringMapValues(stockManifest.GraphID2Path), sortedStringMapValues(candManifest.GraphID2Path)) {
			rep.ManifestDiffs = append(rep.ManifestDiffs, "GraphID2Path values differ")
		}
		stockModules := slices.Clone(stockManifest.ModuleDepend)
		candModules := slices.Clone(candManifest.ModuleDepend)
		slices.Sort(stockModules)
		slices.Sort(candModules)
		if !slices.Equal(stockModules, candModules) {
			rep.ManifestDiffs = append(rep.ManifestDiffs, "ModuleDepend differs")
		}
	}
	return rep, nil
}

// bindAssemblyFieldTypes binds derived func IDs referenced only from
// assembly TypeProp fields (tuple/component) by the same class key the
// emitter interns, mirroring bindStockReturnTypes for graph returns.
func bindAssemblyFieldTypes(asms map[string]*wire.Msg, idx *ProjectIndex, bs *loader.BuiltinSymbol, ids bindings) error {
	ctx := &bind.GraphCtx{Idx: bindIndexOf(idx), BS: bs}
	for file, asm := range asms {
		fi := idx.Files[file]
		if fi == nil || asm == nil {
			continue
		}
		tree := wire.MsgFirst(asm, wire.AssemblyFieldCustomTypeMap)
		if tree == nil {
			continue
		}
		propsByID := map[uint64]*wire.Msg{}
		for _, p := range wire.MsgList(tree, wire.TypeTreeFieldCmpProps) {
			if pid, ok := wire.MsgVar(p, wire.TypePropFieldID); ok {
				propsByID[pid] = p
			}
		}
		compsByOwner := map[string]*wire.Msg{}
		for _, comp := range wire.MsgList(tree, wire.TypeTreeFieldComponents) {
			cid, ok := wire.MsgVar(comp, wire.TypeCompFieldID)
			if !ok {
				continue
			}
			if name := ids[typeSpace][cid]; name != "" {
				compsByOwner[name] = comp
			}
		}
		ctx.File = file
		for i := range fi.Decls {
			d := &fi.Decls[i]
			if d.Kind != "tuple" && d.Kind != "component" {
				continue
			}
			comp := compsByOwner[d.Name]
			if comp == nil {
				continue
			}
			var propIDs []uint64
			if vals, ok := comp.V[wire.TypeCompFieldProps]; ok && len(vals) > 0 {
				propIDs, _ = vals[0].([]uint64)
			}
			for _, m := range d.Members {
				eligible := d.Kind == "tuple" && m.Kind == "tuple-field" || d.Kind == "component" && m.Kind == "field"
				if !eligible || m.TypeNode == nil {
					continue
				}
				class := ctx.FunctionResultClass(syntax.TypeAt(m.TypeNode, file))
				if class == "" {
					continue
				}
				// Match by field name within the owner, not Position:
				// stock prop order need not follow declaration order.
				var prop *wire.Msg
				for _, pid := range propIDs {
					if p := propsByID[pid]; p != nil && wire.MsgStr(p, wire.TypePropFieldName) == m.Name {
						prop = p
						break
					}
				}
				if prop == nil {
					continue
				}
				tid, ok := wire.MsgVar(prop, wire.TypePropFieldType)
				if !ok || tid == 0 {
					continue
				}
				if err := ids.Bind(typeSpace, tid, "struct:"+class); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func parseScriptManifest(data []byte) (emit.ScriptManifest, error) {
	var m emit.ScriptManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	return m, nil
}

func decodeAssembly(data []byte) (*wire.Msg, error) {
	m := wire.DecodeMsg(wire.UnwrapBlob(data), "Assembly")
	if m == nil {
		return nil, fmt.Errorf("invalid assembly blob")
	}
	return m, nil
}

func decodeGraph(data []byte) (*wire.Msg, error) {
	m := wire.DecodeMsg(wire.UnwrapBlob(data), "Graph")
	if m == nil {
		return nil, fmt.Errorf("invalid graph blob")
	}
	return m, nil
}

// readEditorSnapshot pins the reviewed stock dialect snapshot for the
// canonical parity comparator.
func readEditorSnapshot(exe, dir string) (*loader.EditorSnapshot, error) {
	profiles, err := dialect.Profiles()
	if err != nil {
		return nil, err
	}
	ctx, err := generation.NewGenerationFromProfiles(exe, dir, profiles)
	if err != nil {
		return nil, err
	}
	d, err := dialect.DescriptorFor(ctx.Profile)
	if err != nil {
		return nil, err
	}
	return loader.LoadEditorSnapshot(ctx, loader.EmitterContract{
		TupleAssembly:   d.Features.TupleAssembly,
		EnforcePlatform: d.Features.EnforcePlatform,
		IndexedUpdate:   d.Features.IndexedUpdate,
	}, dir, nil, "")
}

func sourceKeyFromDisplay(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "Assets/")
	return p
}

func paritySortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func sortedStringMapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, sourceKeyFromDisplay(v))
	}
	slices.Sort(out)
	return out
}

func bindingNameSet(m map[uint64]string) map[string]bool {
	out := make(map[string]bool, len(m))
	for _, v := range m {
		out[v] = true
	}
	return out
}

type canonicalManifestRow struct {
	Scripts, Components, Props, Enums, Events []string
}

func canonicalManifestRows(m emit.ScriptManifest, ids bindings) (map[string]canonicalManifestRow, error) {
	out := map[string]canonicalManifestRow{}
	for id, row := range m.ScriptDepend {
		src := generation.BlobSourcePath(id)
		if src == "" {
			return nil, fmt.Errorf("cannot recover source path for manifest key %q", id)
		}
		key := sourceKeyFromDisplay(src)
		var c canonicalManifestRow
		for _, sid := range row.Scripts {
			sp := generation.BlobSourcePath(sid)
			if sp == "" {
				return nil, fmt.Errorf("cannot recover script path for %q", sid)
			}
			c.Scripts = append(c.Scripts, sourceKeyFromDisplay(sp))
		}
		sort.Strings(c.Scripts)
		c.Scripts = slices.Compact(c.Scripts)
		var err error
		if c.Props, err = canonicalProps(row.PartialPropItems, ids); err != nil {
			return nil, err
		}
		if c.Components, err = canonicalIDs(row.ComponentItems, ids[typeSpace], "component"); err != nil {
			return nil, err
		}
		if c.Enums, err = canonicalIDs(row.EnumItems, ids[typeSpace], "enum"); err != nil {
			return nil, err
		}
		if c.Events, err = canonicalIDs(row.EventItems, ids[eventSpace], "event"); err != nil {
			return nil, err
		}
		out[key] = c
	}
	return out, nil
}

func canonicalProps(in map[string][]uint64, ids bindings) ([]string, error) {
	var out []string
	for ownerKey, list := range in {
		owner, err := strconv.ParseUint(ownerKey, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("owner key %q: %w", ownerKey, err)
		}
		ownerName := ids[typeSpace][owner]
		for _, pid := range list {
			propName := ids[propSpace][pid]
			if propName == "" {
				return nil, fmt.Errorf("unbound property %d in owner %d", pid, owner)
			}
			if ownerName == "" || !strings.HasPrefix(propName, ownerName+".") {
				return nil, fmt.Errorf("property %q does not belong to owner %d (%q)", propName, owner, ownerName)
			}
			out = append(out, propName)
		}
	}
	sort.Strings(out)
	return out, nil
}

func canonicalIDs(ids []uint64, names map[uint64]string, space string) ([]string, error) {
	var out []string
	for _, id := range ids {
		name := names[id]
		if name == "" {
			return nil, fmt.Errorf("unbound %s ID %d", space, id)
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func bindReturnTypesByCallOp(stock, cand *wire.Msg, stockIDs, candIDs bindings) {
	type key struct {
		op   uint64
		name string
	}
	type pair struct {
		stock, cand uint64
		ok          bool
	}
	pairs := map[key]*pair{}
	var collect func(m *wire.Msg, schema string, side string)
	collect = func(m *wire.Msg, schema string, side string) {
		if m == nil {
			return
		}
		if schema == "FuncCaller" {
			op, _ := wire.MsgVar(m, wire.FuncCallerFieldType)
			name := wire.MsgStr(m, wire.FuncCallerFieldName)
			rt, ok := wire.MsgVar(m, wire.FuncCallerFieldReturnType)
			if ok && rt != 0 && rt != retVoid && rt != retSub {
				k := key{op, name}
				p := pairs[k]
				if p == nil {
					p = &pair{ok: true}
					pairs[k] = p
				}
				if side == "stock" {
					if p.stock != 0 && p.stock != rt {
						p.ok = false
					} else {
						p.stock = rt
					}
				} else {
					if p.cand != 0 && p.cand != rt {
						p.ok = false
					} else {
						p.cand = rt
					}
				}
			}
		}
		for field, values := range m.V {
			spec, ok := wire.Schemas[schema][field]
			if !ok {
				continue
			}
			for _, v := range values {
				if sub, ok := v.(*wire.Msg); ok {
					collect(sub, spec.Sub, side)
				}
			}
		}
	}
	collect(stock, "Graph", "stock")
	collect(cand, "Graph", "cand")
	for k, p := range pairs {
		if !p.ok || p.stock == 0 || p.cand == 0 {
			continue
		}
		if candIDs[typeSpace][p.cand] != "" {
			continue
		}
		if stockIDs[typeSpace][p.stock] != "" {
			// stock already named: bind cand to same name
			_ = candIDs.Bind(typeSpace, p.cand, stockIDs[typeSpace][p.stock])
			continue
		}
		name := fmt.Sprintf("struct:ret:%d:%s:%d", k.op, k.name, p.stock)
		_ = stockIDs.Bind(typeSpace, p.stock, name)
		_ = candIDs.Bind(typeSpace, p.cand, name)
	}
}

func bindLocalVarTypeIDs(stock, cand *wire.Msg, stockIDs, candIDs bindings) {
	collect := func(graph *wire.Msg) map[string]uint64 {
		out := map[string]uint64{}
		for _, f := range wire.MsgList(graph, wire.GraphFieldFunctions) {
			fn := wire.MsgStr(f, wire.FuncCallerFieldName)
			if fn == "" {
				fn = wire.MsgStr(f, wire.FuncCallerFieldID)
			}
			for k, v := range collectDefLocalVars(f, "FuncCaller") {
				out["fn:"+fn+"|"+k] = v
			}
		}
		for i, r := range wire.MsgList(graph, wire.GraphFieldRules) {
			for k, v := range collectDefLocalVars(r, "Rule") {
				out[fmt.Sprintf("rule:%d|", i)+k] = v
			}
		}
		return out
	}
	smap := collect(stock)
	cmap := collect(cand)
	for key, sid := range smap {
		cid, ok := cmap[key]
		if !ok || sid == 0 || cid == 0 {
			continue
		}
		if candIDs[typeSpace][cid] != "" {
			continue
		}
		sname := stockIDs[typeSpace][sid]
		if sname == "" {
			sname = "struct:localtype:" + key
			_ = stockIDs.Bind(typeSpace, sid, sname)
		}
		_ = candIDs.Bind(typeSpace, cid, sname)
	}
}

func collectDefLocalVars(m *wire.Msg, schema string) map[string]uint64 {
	out := map[string]uint64{}
	conflict := map[string]bool{}
	var walk func(*wire.Msg, string)
	walk = func(m *wire.Msg, schema string) {
		if m == nil {
			return
		}
		if schema == "FuncCaller" {
			op, _ := wire.MsgVar(m, wire.FuncCallerFieldType)
			if op == opDefLocalVar {
				params := wire.MsgList(m, wire.FuncCallerFieldParams)
				if len(params) >= 3 {
					// param 0 carries the source declaration position string (field 7).
					declPos := wire.MsgStr(params[0], wire.VarValueFieldStringValue)
					tid, ok := wire.MsgVar(params[2], wire.VarValueFieldInt64Value)
					if declPos != "" && ok && tid != 0 {
						if old, seen := out[declPos]; seen && old != tid {
							conflict[declPos] = true
						} else {
							out[declPos] = tid
						}
					}
				}
			}
		}
		for field, values := range m.V {
			spec, ok := wire.Schemas[schema][field]
			if !ok {
				continue
			}
			for _, v := range values {
				if sub, ok := v.(*wire.Msg); ok {
					walk(sub, spec.Sub)
				}
			}
		}
	}
	walk(m, schema)
	for k := range conflict {
		delete(out, k)
	}
	return out
}

func mergeVarMaps(a, b map[string]uint64) map[string]uint64 {
	if a == nil {
		a = map[string]uint64{}
	}
	for k, v := range b {
		a[k] = v
	}
	return a
}
