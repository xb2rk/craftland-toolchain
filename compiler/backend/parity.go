package backend

// Canonical (ID-independent) output parity between the stock compiler's output
// tree and an emitter bundle. Stock allocates symbol IDs independently on every
// run, so parity is defined at the canonical name/owner level rather than byte
// equality. The comparator never mutates either side.

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"craftland/compiler/contract"
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/blobcodec"
	engine "craftland/compiler/internal/compiler"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/incremental"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/parallel"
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
// one prepared generation and holds no emitter IDs, bind.Bindings or witnesses.
type ParitySourceIndex struct {
	index     *syntax.ProjectIndex
	identity  contract.BundleIdentity
	assetsDir string
	// Captured typeof plans and allocator snapshot from the compile
	// that produced this index (nil on cache-hit compiles whose
	// graphs were reused); lets the comparator skip emission replay.
	plans       map[string]typeOperandPlan
	snapTypes   map[string]uint64
	snapProps   map[string]uint64
	snapDerived map[string]alloc.DerivedType
}

func (req ParityRequest) projectIndex() (*syntax.ProjectIndex, error) {
	if req.Inputs == nil {
		if req.SourceIndex != nil {
			return nil, fmt.Errorf("reusing a parity source index requires prepared inputs")
		}
		return engine.BuildProjectIndex(req.AssetsDir)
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
	return engine.IndexPreparedSources(context.Background(), in, req.SourceOptions.Workers, req.SourceOptions.CacheDir)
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
	add("bind.Bindings", r.BindingDiffs)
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
		key := emit.SourceKeyFromDisplay(wire.MsgStr(asm, 5))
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
		key := emit.SourceKeyFromDisplay(wire.MsgStr(asm, 5))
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
	stockManifest, err := emit.ParseScriptManifest(stockManifestData)
	if err != nil {
		return rep, fmt.Errorf("stock manifest: %w", err)
	}
	var candManifest emit.ScriptManifest
	haveCandManifest := false
	if data, ok := req.EmitterFiles[emit.ScriptManifestFileName]; !ok {
		rep.ManifestDiffs = append(rep.ManifestDiffs, emit.ScriptManifestFileName+": missing")
	} else if m, err := emit.ParseScriptManifest(data); err != nil {
		rep.ManifestDiffs = append(rep.ManifestDiffs, emit.ScriptManifestFileName+": "+err.Error())
	} else {
		candManifest = m
		haveCandManifest = true
	}

	// Graphs keyed by source-relative path through the manifest.
	stockGraphs := map[string]*wire.Msg{}
	for id, rel := range stockManifest.GraphID2Path {
		key := emit.SourceKeyFromDisplay(rel)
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
			key := emit.SourceKeyFromDisplay(rel)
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
	var editorDisk *blobcodec.DiskCache
	if req.SourceOptions.CacheDir != "" {
		editorDisk = incremental.OpenParseCache(req.SourceOptions.CacheDir).Sub("_editorgen")
	}
	var editorSalt string
	if req.Inputs != nil {
		editorSalt = loader.EditorGenKeySalt(req.Inputs.EditorGenFiles)
	}
	editor, err := readEditorSnapshot(req.CompilerPath, req.EditorGenDir, editorDisk, editorSalt)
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
	roles, err := emit.OperandRolesFor(bs, editor.Profile.Roles())
	if err != nil {
		return rep, fmt.Errorf("operand roles: %w", err)
	}
	source, err := req.projectIndex()
	if err != nil {
		return rep, fmt.Errorf("project index: %w", err)
	}
	bi := &bind.Index{Files: source.Files, Order: source.Order, Declarations: bind.NewDeclarationRegistry(source, bs, editor)}
	workers := parityWorkers(req)
	stockIDs, err := bind.AssemblyBindings(stockAsms)
	if err != nil {
		return rep, fmt.Errorf("stock bindings: %w", err)
	}
	candIDs, err := bind.AssemblyBindings(candAsms)
	if err != nil {
		return rep, fmt.Errorf("emitter bindings: %w", err)
	}
	bindSide := func(side string, ids bind.Bindings, asms, graphs map[string]*wire.Msg) error {
		if err := bind.BindEditorIDs(ids, editor); err != nil {
			return fmt.Errorf("%s editor bindings: %w", side, err)
		}
		if err := emit.BindAssemblyGenerics(asms, ids, bs); err != nil {
			return fmt.Errorf("%s generic bindings: %w", side, err)
		}
		if err := bindEventTypes(source, asms, ids, editor.Profile.Symbol.Seed); err != nil {
			return fmt.Errorf("%s event type bindings: %w", side, err)
		}
		if err := bind.BindBuiltinPropertyNames(bs, ids); err != nil {
			return fmt.Errorf("%s property bindings: %w", side, err)
		}
		if err := bind.BindStockReceiverTypes(graphs, ids, editor.Profile.Symbol.Seed); err != nil {
			return fmt.Errorf("%s receiver witness: %w", side, err)
		}
		if err := bind.BindStockReturnTypes(graphs, bi, bs, editor, ids); err != nil {
			return fmt.Errorf("%s return-type witness: %w", side, err)
		}
		if err := bindAssemblyFieldTypes(asms, source, bs, ids, workers); err != nil {
			return fmt.Errorf("%s assembly-field witness: %w", side, err)
		}
		return nil
	}
	// The two sides bind independently (disjoint ID maps and decoded
	// trees; shared editor/builtin/index inputs are read-only here), so
	// run them concurrently. Error precedence stays stock-first.
	var stockErr, candErr error
	var bindWg sync.WaitGroup
	bindWg.Add(1)
	go func() {
		defer bindWg.Done()
		stockErr = bindSide("stock", stockIDs, stockAsms, stockGraphs)
	}()
	candErr = bindSide("emitter", candIDs, candAsms, candGraphs)
	bindWg.Wait()
	if stockErr != nil {
		return rep, stockErr
	}
	if candErr != nil {
		return rep, candErr
	}
	var plans map[string]typeOperandPlan
	var refs bind.Bindings
	if req.SourceIndex != nil && req.SourceIndex.plans != nil {
		plans, refs, err = typeOperandPlansCaptured(req.SourceIndex, bs, editor, req.Debug, workers)
		if err == errCapturedIncomplete {
			// e.g. graphs served from the L2 cache carry no marks:
			// fall back to the emission replay.
			plans, refs, err = nil, nil, nil
		}
	}
	if plans == nil {
		plans, refs, err = typeOperandPlans(source, bs, editor, req.Debug, workers)
	}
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
			bindReturnTypesByCallOp(key, stockGraphs[key], gm, stockIDs, candIDs)
		}
	}
	// Bind DefLocalVar type IDs by local var name within same function (S1).
	for _, key := range paritySortedKeys(stockGraphs) {
		if gm, ok := candGraphs[key]; ok {
			bindLocalVarTypeIDs(stockGraphs[key], gm, stockIDs, candIDs)
		}
	}

	// Canonical assembly parity, including owner/PropID bind.Bindings.
	asmDiffs, wantAsmUnproven, gotAsmUnproven, err := canonicalCompareMaps(stockAsms, candAsms, "Assembly", stockIDs, candIDs, roles, stockTypes.marks, candidateTypes.marks, workers)
	if err != nil {
		return rep, err
	}
	rep.AssemblyDiffs = append(rep.AssemblyDiffs, asmDiffs...)
	for _, key := range paritySortedKeys(candAsms) {
		if _, ok := stockAsms[key]; !ok {
			rep.AssemblyDiffs = append(rep.AssemblyDiffs, "extra in emitter: "+key)
		}
	}
	if !maps.Equal(bindingNameSet(stockIDs[bind.PropSpace]), bindingNameSet(candIDs[bind.PropSpace])) {
		rep.BindingDiffs = append(rep.BindingDiffs, "owner/property names differ")
	}

	// Canonical graph parity.
	graphDiffs, wantGraphUnproven, gotGraphUnproven, err := canonicalCompareMaps(stockGraphs, candGraphs, "Graph", stockIDs, candIDs, roles, stockTypes.marks, candidateTypes.marks, workers)
	if err != nil {
		return rep, err
	}
	rep.GraphDiffs = append(rep.GraphDiffs, graphDiffs...)
	for _, key := range paritySortedKeys(candGraphs) {
		if _, ok := stockGraphs[key]; !ok {
			rep.GraphDiffs = append(rep.GraphDiffs, "extra in emitter: "+key)
		}
	}
	for k := range wantGraphUnproven {
		wantAsmUnproven[k] = true
	}
	for k := range gotGraphUnproven {
		gotAsmUnproven[k] = true
	}
	if len(wantAsmUnproven) != 0 || len(gotAsmUnproven) != 0 {
		rep.BindingDiffs = append(rep.BindingDiffs,
			fmt.Sprintf("unproven generation operands: stock=%d emitter=%d", len(wantAsmUnproven), len(gotAsmUnproven)))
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
func bindAssemblyFieldTypes(asms map[string]*wire.Msg, idx *syntax.ProjectIndex, bs *loader.BuiltinSymbol, ids bind.Bindings, workers int) error {
	// Files bind independently except for the shared ids map: each worker
	// collects its additions locally and they merge in sorted file order
	// afterwards, preserving ids.Bind conflict semantics deterministically.
	files := paritySortedKeys(asms)
	nw := workers
	if nw < 1 {
		nw = 1
	}
	if nw > len(files) && len(files) > 0 {
		nw = len(files)
	}
	type fieldBind struct {
		tid uint64
		key bind.BindingKey
	}
	type fileResult struct{ adds []fieldBind }
	results := make([]fileResult, len(files))
	bidx := &bind.Index{Files: idx.Files, Order: idx.Order}
	ctxs := make([]bind.GraphCtx, nw)
	for i := range ctxs {
		ctxs[i] = bind.GraphCtx{Idx: bidx, BS: bs}
	}
	parallel.ForContext(context.Background(), nw, len(files), func(w, j int) {
		file := files[j]
		asm := asms[file]
		fi := idx.Files[file]
		if fi == nil || asm == nil {
			return
		}
		tree := wire.MsgFirst(asm, wire.AssemblyFieldCustomTypeMap)
		if tree == nil {
			return
		}
		ctx := &ctxs[w]
		ctx.File = file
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
			if name := ids[bind.TypeSpace][cid]; name != "" {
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
				results[j].adds = append(results[j].adds, fieldBind{tid, bind.FuncDerivedBindingKey(class)})
			}
		}
	})
	for _, r := range results {
		for _, add := range r.adds {
			if err := bind.BindKey(ids, add.key, add.tid); err != nil {
				return err
			}
		}
	}
	return nil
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

// parityWorkers resolves the worker count for comparator passes: the
// request's configured workers, else the capped default (min(NumCPU,4)).
func parityWorkers(req ParityRequest) int {
	if req.SourceOptions.Workers > 0 {
		return req.SourceOptions.Workers
	}
	return parallel.DefaultWorkers()
}

// canonicalCompareMaps canonicalizes paired stock/candidate messages in
// parallel (one independent job per source key) and returns diffs in
// sorted key order plus the union of unproven-operand evidence per side.
// Each job uses its own canonicalizer so the unproven sets never race;
// ids/roles/typeOperands are read-only by this stage.
func canonicalCompareMaps(stock, cand map[string]*wire.Msg, schema string, stockIDs, candIDs bind.Bindings, roles map[uint64]generation.OperandRole, stockOps, candOps map[*wire.Msg]bool, workers int) ([]string, map[string]bool, map[string]bool, error) {
	keys := paritySortedKeys(stock)
	type result struct {
		missing                   bool
		wantKey, gotKey           []byte
		wantErr, gotErr           error
		wantUnproven, gotUnproven map[string]bool
	}
	results := make([]result, len(keys))
	parallel.ForContext(context.Background(), workers, len(keys), func(_, j int) {
		key := keys[j]
		cm, ok := cand[key]
		if !ok {
			results[j].missing = true
			return
		}
		wantCan := canonicalizer{ids: stockIDs, roles: roles, typeOperands: stockOps, unproven: map[string]bool{}}
		gotCan := canonicalizer{ids: candIDs, roles: roles, typeOperands: candOps, unproven: map[string]bool{}}
		results[j].wantKey, results[j].wantErr = wantCan.key(stock[key], schema, "")
		if results[j].wantErr == nil {
			results[j].gotKey, results[j].gotErr = gotCan.key(cm, schema, "")
		}
		results[j].wantUnproven = wantCan.unproven
		results[j].gotUnproven = gotCan.unproven
	})
	var diffs []string
	wantUnproven := map[string]bool{}
	gotUnproven := map[string]bool{}
	for j, key := range keys {
		r := results[j]
		for k := range r.wantUnproven {
			wantUnproven[k] = true
		}
		for k := range r.gotUnproven {
			gotUnproven[k] = true
		}
		if r.missing {
			diffs = append(diffs, "missing in emitter: "+key)
			continue
		}
		if r.wantErr != nil {
			return diffs, wantUnproven, gotUnproven, fmt.Errorf("canonical stock %s %s: %w", strings.ToLower(schema), key, r.wantErr)
		}
		if r.gotErr != nil {
			diffs = append(diffs, key+": "+r.gotErr.Error())
			continue
		}
		if !bytes.Equal(r.gotKey, r.wantKey) {
			diffs = append(diffs, key)
		}
	}
	return diffs, wantUnproven, gotUnproven, nil
}

// readEditorSnapshot pins the reviewed stock dialect snapshot for the
// canonical parity comparator.
func readEditorSnapshot(exe, dir string, disk *blobcodec.DiskCache, salt string) (*loader.EditorSnapshot, error) {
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
	}, dir, disk, salt)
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
		out = append(out, emit.SourceKeyFromDisplay(v))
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

func canonicalManifestRows(m emit.ScriptManifest, ids bind.Bindings) (map[string]canonicalManifestRow, error) {
	out := map[string]canonicalManifestRow{}
	for id, row := range m.ScriptDepend {
		src := generation.BlobSourcePath(id)
		if src == "" {
			return nil, fmt.Errorf("cannot recover source path for manifest key %q", id)
		}
		key := emit.SourceKeyFromDisplay(src)
		var c canonicalManifestRow
		for _, sid := range row.Scripts {
			sp := generation.BlobSourcePath(sid)
			if sp == "" {
				return nil, fmt.Errorf("cannot recover script path for %q", sid)
			}
			c.Scripts = append(c.Scripts, emit.SourceKeyFromDisplay(sp))
		}
		sort.Strings(c.Scripts)
		c.Scripts = slices.Compact(c.Scripts)
		var err error
		if c.Props, err = canonicalProps(row.PartialPropItems, ids); err != nil {
			return nil, err
		}
		if c.Components, err = canonicalIDs(row.ComponentItems, ids[bind.TypeSpace], "component"); err != nil {
			return nil, err
		}
		if c.Enums, err = canonicalIDs(row.EnumItems, ids[bind.TypeSpace], "enum"); err != nil {
			return nil, err
		}
		if c.Events, err = canonicalIDs(row.EventItems, ids[bind.EventSpace], "event"); err != nil {
			return nil, err
		}
		out[key] = c
	}
	return out, nil
}

func canonicalProps(in map[string][]uint64, ids bind.Bindings) ([]string, error) {
	var out []string
	for ownerKey, list := range in {
		owner, err := strconv.ParseUint(ownerKey, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("owner key %q: %w", ownerKey, err)
		}
		ownerName := ids[bind.TypeSpace][owner]
		for _, pid := range list {
			propName := ids[bind.PropSpace][pid]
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

func bindReturnTypesByCallOp(file string, stock, cand *wire.Msg, stockIDs, candIDs bind.Bindings) {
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
			if ok && rt != 0 && rt != bind.RetVoid && rt != bind.RetSub {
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
		if candIDs[bind.TypeSpace][p.cand] != "" {
			continue
		}
		if existing := stockIDs[bind.TypeSpace][p.stock]; existing != "" {
			// stock already named: bind cand to same name
			_ = bind.BindKey(candIDs, bind.NamedBindingKey(bind.TypeSpace, "func-return", existing), p.cand)
			continue
		}
		key := bind.FuncReturnBindingKey(file, k.op, k.name)
		_ = bind.BindKey(stockIDs, key, p.stock)
		_ = bind.BindKey(candIDs, key, p.cand)
	}
}

func bindLocalVarTypeIDs(stock, cand *wire.Msg, stockIDs, candIDs bind.Bindings) {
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
		if candIDs[bind.TypeSpace][cid] != "" {
			continue
		}
		sname := stockIDs[bind.TypeSpace][sid]
		if sname == "" {
			lk := bind.LocalTypeBindingKey(key)
			sname = lk.Name
			_ = bind.BindKey(stockIDs, lk, sid)
		}
		_ = bind.BindKey(candIDs, bind.NamedBindingKey(bind.TypeSpace, "local-type", sname), cid)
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
			if op == bind.DefaultOpcodeTable().DefLocalVar {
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
