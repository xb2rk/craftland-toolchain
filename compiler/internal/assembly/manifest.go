package assembly

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/toolchain"
)

// OperandSpace is the ID space a caller parameter position
// carries for dependency purposes. Roles are caller-supplied
// profile data keyed by FuncCaller.Type opcode; this package
// never invents positions — a nil table simply means
// boxed-int64 operands contribute nothing.
type OperandSpace string

const (
	SpaceProp  OperandSpace = "prop"
	SpaceEvent OperandSpace = "event"
)

// OperandRole marks one parameter position of one caller opcode
// as carrying prop/event IDs.
type OperandRole struct {
	Space    OperandSpace
	Position int
}

// DependencyRow is one graph's manifest dependency row.
type DependencyRow struct {
	Scripts          []string
	ComponentItems   []uint64
	PartialPropItems map[string][]uint64
	EnumItems        []uint64
	EventItems       []uint64
}

// ScriptManifest is the ScriptManifest.json shape.
// ElementEnumValueIDs is keyed by element-enum type name in
// this generation (stock keys numeric enum IDs; the numeric
// join needs the reviewed element table — recorded drift in
// FEATURE-MATRIX facts-index-graphrow).
type ScriptManifest struct {
	ScriptDepend        map[string]DependencyRow
	ModuleDepend        []string
	ForceExportScripts  map[string][]string
	GraphID2Path        map[string]string
	ElementEnumValueIDs map[string]json.RawMessage
}

// NewScriptManifest returns an empty manifest with initialized maps.
func NewScriptManifest() *ScriptManifest {
	return &ScriptManifest{
		ScriptDepend:        map[string]DependencyRow{},
		GraphID2Path:        map[string]string{},
		ForceExportScripts:  map[string][]string{},
		ElementEnumValueIDs: map[string]json.RawMessage{},
	}
}

// ManifestInput carries the session-computed manifest edges
// the builder cannot derive from wire alone: library module
// names for ModuleDepend, and per-graph direct project imports
// (source path -> imported source paths) whose blob IDs union
// into ScriptDepend Scripts. Stock's
// imports-repeated-x3 spelling is a recorded intentional
// delta, not mimicked here.
type ManifestInput struct {
	ModuleDepend  []string
	ScriptImports map[string][]string
	// EnumIDs maps element-enum type name -> numeric enum ID
	// (stock manifest key shape). Types absent here keep the
	// by-name key (recorded drift for hermetic calls).
	EnumIDs map[string]dialect.ID
	// ElementEnumValueIDs, when non-nil, is used verbatim as
	// the manifest element-enum table (session precomputes it
	// in recorder encounter order); nil keeps the
	// facts merge below for hermetic callers.
	ElementEnumValueIDs map[string]json.RawMessage
}

// BuildManifest assembles the ScriptManifest from per-graph
// rows: GraphID2Path for every graph, ScriptDepend only for
// non-empty rows (import edges from in count), force-export
// for static graphs with listeners, ModuleDepend from in, and
// element-enum values merged program-wide from facts (values
// JSON-sorted).
func BuildManifest(files []*ir.File, graphs []emit.EmittedGraph, rows map[string]DependencyRow, factsByFile map[string]*GraphFacts, ed *toolchain.EditorSnapshot, in *ManifestInput) (*ScriptManifest, *contract.Bag) {
	bag := &contract.Bag{}
	m := NewScriptManifest()
	byPath := map[string]*ir.File{}
	for _, f := range files {
		if f != nil {
			byPath[f.Path] = f
		}
	}
	// importIDs resolves direct-import blob IDs for one
	// source path (graph or header), reporting failure via
	// bag like the graph loop always has.
	importIDs := func(srcPath string, imps []string) ([]string, bool) {
		ids := make([]string, 0, len(imps))
		okAll := true
		for _, imp := range imps {
			impID, err := GraphID(ed, imp)
			if err != nil {
				bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{Path: srcPath}, "import graph ID for %s: %v", imp, err)
				okAll = false
				continue
			}
			ids = append(ids, impID)
		}
		return ids, okAll
	}
	// finalizeRow applies the shared row ending: direct
	// import blob IDs union into the row's dependency-path
	// Scripts (from GraphRow), then sorted + compacted.
	// Stock instead repeats the import list x3 verbatim
	// (stock probe) — a recorded intentional delta (matrix
	// manifest-scripts-order); validate.link requires
	// graph-link targets present, which the union gives.
	// PartialPropItems defaults to {} (stock rows never
	// carry null).
	finalizeRow := func(srcPath string, row DependencyRow) DependencyRow {
		if in != nil && len(in.ScriptImports[srcPath]) > 0 {
			if ids, okAll := importIDs(srcPath, in.ScriptImports[srcPath]); okAll {
				row.Scripts = append(row.Scripts, ids...)
				sort.Strings(row.Scripts)
				row.Scripts = slices.Compact(row.Scripts)
			}
		}
		if row.PartialPropItems == nil {
			row.PartialPropItems = map[string][]uint64{}
		}
		return row
	}
	seenIDs := map[string]string{}
	for _, g := range graphs {
		id, err := GraphID(ed, g.Path)
		if err != nil {
			bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{Path: g.Path}, "graph ID: %v", err)
			continue
		}
		if prev, dup := seenIDs[id]; dup && prev != g.Path {
			bag.Errorf(RuleAssemblyConflict, contract.PhaseAssembly, contract.Span{Path: g.Path}, "graph ID collision for %s and %s", prev, g.Path)
			continue
		}
		seenIDs[id] = g.Path
		m.GraphID2Path[id] = DisplayPath(g.Path)
		row := finalizeRow(g.Path, rows[g.Path])
		if rowNonEmpty(row) {
			m.ScriptDepend[id] = row
		}
		if f := byPath[g.Path]; f != nil && f.Graph != nil && f.Graph.Static && len(f.Graph.Events) > 0 {
			m.ForceExportScripts[id] = []string{id}
		}
	}
	// Header-only files (no graph) still carry ScriptDepend
	// rows in stock manifests (e.g. PVZ CustomEvent.fcc:
	// import edges only, no GraphID2Path entry). Their rows
	// come from the same ScriptImports edges graphs use;
	// facts rows keyed by header path win when present.
	for _, f := range files {
		if f == nil || f.Graph != nil {
			continue
		}
		row := finalizeRow(f.Path, rows[f.Path])
		if !rowNonEmpty(row) {
			continue
		}
		id, err := GraphID(ed, f.Path)
		if err != nil {
			bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{Path: f.Path}, "header graph ID: %v", err)
			continue
		}
		if prev, dup := seenIDs[id]; dup && prev != f.Path {
			bag.Errorf(RuleAssemblyConflict, contract.PhaseAssembly, contract.Span{Path: f.Path}, "graph ID collision for %s and %s", prev, f.Path)
			continue
		}
		seenIDs[id] = f.Path
		m.ScriptDepend[id] = row
	}
	if in != nil && len(in.ModuleDepend) > 0 {
		seen := map[string]bool{}
		for _, name := range in.ModuleDepend {
			if name != "" && !seen[name] {
				seen[name] = true
				m.ModuleDepend = append(m.ModuleDepend, name)
			}
		}
		sort.Strings(m.ModuleDepend)
	}
	if in != nil && in.ElementEnumValueIDs != nil {
		m.ElementEnumValueIDs = in.ElementEnumValueIDs
		return m, bag
	}
	// Element-enum values merged program-wide, grouped by type.
	byType := map[string]map[any]bool{}
	for _, facts := range factsByFile {
		if facts == nil {
			continue
		}
		for key, values := range facts.Elements {
			typeName, _, _ := strings.Cut(key, ".")
			if byType[typeName] == nil {
				byType[typeName] = map[any]bool{}
			}
			for v := range values {
				byType[typeName][v] = true
			}
		}
	}
	types := make([]string, 0, len(byType))
	for t := range byType {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, t := range types {
		ordered := make([]any, 0, len(byType[t]))
		for v := range byType[t] {
			ordered = append(ordered, v)
		}
		sort.Slice(ordered, func(i, j int) bool {
			return fmt.Sprint(ordered[i]) < fmt.Sprint(ordered[j])
		})
		data, err := json.Marshal(ordered)
		if err != nil {
			bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "element values for %s: %v", t, err)
			continue
		}
		key := t
		if in != nil && in.EnumIDs != nil {
			if id, ok := in.EnumIDs[t]; ok {
				key = strconv.FormatInt(int64(id), 10)
			}
		}
		m.ElementEnumValueIDs[key] = data
	}
	return m, bag
}

// GroupElementEnumValues groups resolved element-enum
// values by enum type in recorder encounter order (stock
// order is deterministic encounter order), deduped per key,
// with keys joined to numeric enum IDs when available.
// Returns nil when nothing resolves. Session owns the
// EnumIDs join and the resolved-value derivation; assembly
// owns the grouping shape BuildManifest consumes.
func GroupElementEnumValues(elements *sema.ElementEnumRecorder, resolved map[string]sema.ElementEnumValue, enumIDs map[string]dialect.ID) map[string]json.RawMessage {
	if elements == nil || resolved == nil {
		return nil
	}
	groups := map[string][]any{}
	seenVal := map[string]map[any]bool{}
	var keyOrder []string
	for _, req := range elements.Order() {
		v, ok := resolved[req.Key()]
		if !ok {
			continue // DeriveFacts reports unresolved fail-closed
		}
		key := req.Type
		if id, ok := enumIDs[key]; ok {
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
	if len(groups) == 0 {
		return nil
	}
	out := map[string]json.RawMessage{}
	for _, k := range keyOrder {
		if data, err := json.Marshal(groups[k]); err == nil {
			out[k] = data
		}
	}
	return out
}

func rowNonEmpty(r DependencyRow) bool {
	return len(r.Scripts) > 0 || len(r.ComponentItems) > 0 ||
		len(r.PartialPropItems) > 0 || len(r.EnumItems) > 0 || len(r.EventItems) > 0
}
