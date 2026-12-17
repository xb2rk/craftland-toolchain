package compiler

// Canonical (ID-independent) output parity between the stock compiler's output
// tree and an emitter bundle. Stock allocates symbol IDs independently on every
// run, so parity is defined at the canonical name/owner level rather than byte
// equality. The comparator never mutates either side.

import (
	"bytes"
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

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/generation"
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
	stockManifestData, err := readStock(scriptManifestFileName)
	if err != nil {
		return rep, err
	}
	stockManifest, err := parseScriptManifest(stockManifestData)
	if err != nil {
		return rep, fmt.Errorf("stock manifest: %w", err)
	}
	var candManifest scriptManifest
	haveCandManifest := false
	if data, ok := req.EmitterFiles[scriptManifestFileName]; !ok {
		rep.ManifestDiffs = append(rep.ManifestDiffs, scriptManifestFileName+": missing")
	} else if m, err := parseScriptManifest(data); err != nil {
		rep.ManifestDiffs = append(rep.ManifestDiffs, scriptManifestFileName+": "+err.Error())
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
	bs, err := loadBuiltinSymbol(filepath.Join(req.ToolchainDir, "BuiltinSymbol.json"))
	if err != nil {
		return rep, fmt.Errorf("builtin symbol: %w", err)
	}
	if err := loadCallables(req.ToolchainDir, bs); err != nil {
		return rep, fmt.Errorf("callables: %w", err)
	}
	roles, err := bs.operandRoles(profileOperandRoles(editor.profile))
	if err != nil {
		return rep, fmt.Errorf("operand roles: %w", err)
	}
	idx, err := buildProjectIndex(req.AssetsDir, true, nil, 1)
	if err != nil {
		return rep, fmt.Errorf("project index: %w", err)
	}
	stockIDs, err := assemblyBindings(stockAsms)
	if err != nil {
		return rep, fmt.Errorf("stock bindings: %w", err)
	}
	candIDs, err := assemblyBindings(candAsms)
	if err != nil {
		return rep, fmt.Errorf("emitter bindings: %w", err)
	}
	bindSide := func(side string, ids bindings, asms, graphs map[string]*wire.Msg) error {
		if err := bindEditorIDs(ids, editor); err != nil {
			return fmt.Errorf("%s editor bindings: %w", side, err)
		}
		if err := bindAssemblyGenerics(asms, ids, bs); err != nil {
			return fmt.Errorf("%s generic bindings: %w", side, err)
		}
		if err := bindEventTypes(idx, asms, ids, editor.profile.Symbol.Seed); err != nil {
			return fmt.Errorf("%s event type bindings: %w", side, err)
		}
		if err := bs.bindPropertyNames(ids); err != nil {
			return fmt.Errorf("%s property bindings: %w", side, err)
		}
		if err := bindStockReceiverTypes(graphs, ids, editor.profile.Symbol.Seed); err != nil {
			return fmt.Errorf("%s receiver witness: %w", side, err)
		}
		if err := bindStockReturnTypes(graphs, idx, bs, editor, ids); err != nil {
			return fmt.Errorf("%s return-type witness: %w", side, err)
		}
		return nil
	}
	if err := bindSide("stock", stockIDs, stockAsms, stockGraphs); err != nil {
		return rep, err
	}
	if err := bindSide("emitter", candIDs, candAsms, candGraphs); err != nil {
		return rep, err
	}

	// Canonical assembly parity, including owner/PropID bindings.
	wantCan := canonicalizer{ids: stockIDs, roles: roles, unproven: map[string]bool{}}
	gotCan := canonicalizer{ids: candIDs, roles: roles, unproven: map[string]bool{}}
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

func parseScriptManifest(data []byte) (scriptManifest, error) {
	var m scriptManifest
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
func readEditorSnapshot(exe, dir string) (*editorSnapshot, error) {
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
	return loadEditorSnapshot(ctx, emitterContract{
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

// bindEventTypes names anonymous derived event parameter types by matching
// event declarations in source order. Stock and candidate assign different
// numeric IDs to the same structural type, so parity compares their names.
func bindEventTypes(idx *ProjectIndex, assemblies map[string]*wire.Msg, ids bindings, seed uint64) error {
	seen := map[string]uint64{}
	for file, asm := range assemblies {
		fi := idx.Files[file]
		if fi == nil {
			continue
		}
		decls := map[string]Decl{}
		for _, d := range fi.Decls {
			if d.Kind != "event" {
				continue
			}
			if _, dup := decls[d.Name]; dup {
				return fmt.Errorf("duplicate source event %s", d.Name)
			}
			decls[d.Name] = d
		}
		for _, m := range wire.MsgList(asm, wire.AssemblyFieldCustomEventData) {
			n := wire.MsgStr(m, wire.CustomEventFieldName)
			d, ok := decls[n]
			if !ok {
				continue
			}
			types := wire.MsgPacked(m, wire.CustomEventFieldArgsType)
			names := m.V[5]
			if len(types) != len(d.Params) || len(names) != len(d.Params) {
				continue
			}
			matches := true
			for i, p := range d.Params {
				if names[i] != p.Name {
					matches = false
					break
				}
			}
			if !matches {
				continue
			}
			for i, p := range d.Params {
				shape, found := findTypeShape(idx, cleanType(p.Type))
				if !found {
					continue
				}
				id := types[i]
				if name := ids[tupleSpace][id]; name != "" {
					if shape.kind != "tuple" || shape.name != name {
						return fmt.Errorf("tuple %d has incompatible witness %s", id, shape.key)
					}
					continue
				}
				key := "struct:" + shape.key
				if id <= seed || (seen[key] != 0 && seen[key] != id) {
					return fmt.Errorf("type %d has incompatible witness %s", id, key)
				}
				if err := ids.bind(typeSpace, id, key); err != nil {
					return err
				}
				seen[key] = id
			}
		}
	}
	return nil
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

func canonicalManifestRows(m scriptManifest, ids bindings) (map[string]canonicalManifestRow, error) {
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
