package assembly

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

// OperandSpace is the ID space a caller parameter position
// carries for dependency purposes (V1 generation.OperandRole
// spaces). Roles are caller-supplied profile data keyed by
// FuncCaller.Type opcode: the reviewed role table (inferred
// from builtin EventID/PropID signatures) is Phase 6 stock
// probe work, so Phase 5 never invents positions — a nil table
// simply means boxed-int64 operands contribute nothing.
type OperandSpace string

const (
	SpaceProp  OperandSpace = "prop"
	SpaceEvent OperandSpace = "event"
)

// OperandRole marks one parameter position of one caller opcode
// as carrying prop/event IDs (V1 generation.OperandRole).
type OperandRole struct {
	Space    OperandSpace
	Position int
}

// DependencyRow is one graph's manifest dependency row (V1
// emit.DependencyRow, field-for-field).
type DependencyRow struct {
	Scripts          []string
	ComponentItems   []uint64
	PartialPropItems map[string][]uint64
	EnumItems        []uint64
	EventItems       []uint64
}

// ScriptManifest is the ScriptManifest.json shape (V1
// emit.ScriptManifest). ElementEnumValueIDs is keyed by
// element-enum type name in this generation (V1 keys numeric
// enum IDs; the numeric join needs the reviewed element table
// — recorded drift in FEATURE-MATRIX facts-index-graphrow).
type ScriptManifest struct {
	ScriptDepend        map[string]DependencyRow
	ModuleDepend        []string
	ForceExportScripts  map[string][]string
	GraphID2Path        map[string]string
	ElementEnumValueIDs map[string]json.RawMessage
}

// NewScriptManifest returns an empty manifest with initialized
// maps (V1 newManifest).
func NewScriptManifest() *ScriptManifest {
	return &ScriptManifest{
		ScriptDepend:        map[string]DependencyRow{},
		GraphID2Path:        map[string]string{},
		ForceExportScripts:  map[string][]string{},
		ElementEnumValueIDs: map[string]json.RawMessage{},
	}
}

type propertyEdge struct {
	owner           uint64
	name, ownerName string
}

// Index is the dependency index built from emitted assemblies
// plus the editor tier (V1 buildDependencyIndex output). It is
// immutable after construction; GraphRow merges per-graph
// facts into it.
type Index struct {
	props                            map[uint64]propertyEdge
	compPaths, enumPaths, eventPaths map[uint64]string
	propertyNames                    map[uint64]string
	editor                           *toolchain.EditorSnapshot
}

// SymbolNumbers resolves every space-allocated declaration in
// reg to its frozen numeric ID, inverted (numeric ID ->
// declaration identity). Field members join through SpaceProp
// (SpaceForKind covers top-level kinds only). Both inputs nil
// yields an empty table. This is the single numeric<->identity
// join for the assembly stage: BuildIndex (tuple detection,
// property edges) and BindingNames build on it; session must
// not rebuild it by hand.
func SymbolNumbers(reg *sema.Registry, al *alloc.Allocator) map[uint64]sema.SymbolID {
	out := map[uint64]sema.SymbolID{}
	if reg == nil {
		return out
	}
	for _, sym := range reg.Symbols() {
		space, ok := sema.SpaceForKind(sym.ID.Kind)
		if !ok {
			if sym.ID.Kind != sema.KindField {
				continue
			}
			space = alloc.SpaceProp
		}
		if al != nil {
			if id, ok2 := al.IDFor(space, sym.ID.String()); ok2 {
				out[id.Uint64()] = sym.ID
				continue
			}
		}
		// Stock parts carry joined wire IDs, never allocations.
		if id, ok2 := reg.WireID(sym.ID); ok2 {
			out[id.Uint64()] = sym.ID
		}
	}
	return out
}

// BindingNames returns the id -> declaration-name table the
// generics binder resolves type arguments against (V1's
// TypeSpace text join): every space-allocated (non-field)
// symbol by bare name, over caller-supplied pin names. The
// caller owns pin/erased entries; BindAssemblyGenerics fills
// erased families itself.
func BindingNames(reg *sema.Registry, al *alloc.Allocator) map[uint64]string {
	out := map[uint64]string{}
	for id, sym := range SymbolNumbers(reg, al) {
		if sym.Kind == sema.KindField {
			continue
		}
		out[id] = sym.Name
	}
	return out
}

// BuildIndex constructs the dependency index from emitted
// assemblies (V1 emit/buildDependencyIndex): editor components,
// events, props and enums seed the tables with empty paths;
// each assembly then claims its component/enum/event IDs with
// its source path. Tuple components (declare=64 shapes) are
// skipped as component owners exactly as V1 does via the tuple
// space. Conflicting property bindings (same prop ID, different
// owner or member name) fail closed.
//
// reg/al supply typed name joins (member symbol for a prop ID,
// tuple detection for an owner ID); both may be nil for
// hermetic hand-built assemblies, in which case edges carry no
// names and conflict checks reduce to owner comparison.
func BuildIndex(asms []emit.EmittedAssembly, ed *toolchain.EditorSnapshot, reg *sema.Registry, al *alloc.Allocator) (*Index, *contract.Bag) {
	bag := &contract.Bag{}
	d := &Index{
		props:         map[uint64]propertyEdge{},
		compPaths:     map[uint64]string{},
		enumPaths:     map[uint64]string{},
		eventPaths:    map[uint64]string{},
		propertyNames: map[uint64]string{},
		editor:        ed,
	}
	// Typed joins: numeric ID -> declaration identity.
	numToSym := SymbolNumbers(reg, al)
	for id, sym := range numToSym {
		if sym.Kind == sema.KindField {
			d.propertyNames[id] = sym.String()
		}
	}
	// Native mirror properties (signed wire identities) are
	// seeded with their declaring component's joined ID:
	// no assembly claims them (builtin assemblies come from
	// the mirror), but facts and wire operands reference
	// them by (owner, signed ID) and must bind.
	if reg != nil {
		for id, sym := range numToSym {
			if sym.Kind != sema.KindField || int64(id) >= 0 {
				continue
			}
			// The declaring part may be a split continuation:
			// the canonical component symbol (first part in the
			// origin) carries the joined ID, not the member's
			// own module.
			var ownerSym sema.SymbolID
			for _, e := range reg.Entries(sema.KindComponent, sym.Owner) {
				if e.Module.Origin == sym.Origin {
					ownerSym = e.Symbol.ID
					break
				}
			}
			ownerID, ok := reg.WireID(ownerSym)
			if !ok && ownerSym != (sema.SymbolID{}) {
				if space, okSpace := sema.SpaceForKind(sema.KindComponent); okSpace && al != nil {
					ownerID, ok = al.IDFor(space, ownerSym.String())
				}
			}
			if !ok {
				continue
			}
			d.props[id] = propertyEdge{owner: ownerID.Uint64(), name: sym.Name, ownerName: sym.Owner}
		}
	}
	if ed != nil {
		for _, id := range ed.Components {
			d.compPaths[id.Uint64()] = ""
		}
		for _, ev := range ed.Events {
			if ev.ID != 0 {
				d.eventPaths[ev.ID.Uint64()] = ""
			}
		}
		for id, p := range ed.Props {
			d.props[id.Uint64()] = propertyEdge{owner: p.OwnerID.Uint64(), name: p.Name, ownerName: p.Component}
			d.compPaths[p.OwnerID.Uint64()] = ""
			if p.Component != "" {
				d.propertyNames[id.Uint64()] = p.Component + "." + p.Name
			}
		}
		for id := range ed.EnumTypes {
			d.enumPaths[id.Uint64()] = ""
		}
	}
	for _, a := range asms {
		if a.Msg == nil {
			continue
		}
		tree := a.Msg.GetMessage(wire.Assembly_CustomTypeMap)
		for _, c := range tree.GetMessages(wire.TypeTree_Components) {
			owner, _ := c.GetVar(wire.TypeComp_ID)
			if sym, ok := numToSym[owner]; ok && sym.Kind == sema.KindTuple {
				continue
			}
			d.compPaths[owner] = a.Path
			for _, pid := range c.GetPacked(wire.TypeComp_Props) {
				edge := propertyEdge{owner: owner}
				if msym, ok := numToSym[pid]; ok {
					edge.name = msym.Name
					edge.ownerName = msym.Owner
				}
				if old, dup := d.props[pid]; dup {
					if old.owner != owner || (edge.name != "" && old.name != "" && old.name != edge.name) {
						bag.Errorf(RuleAssemblyConflict, contract.PhaseAssembly, contract.Span{Path: a.Path},
							"conflicting property binding %d for component %d", pid, owner)
						continue
					}
					// Fill typed names the editor seed lacked.
					if old.name == "" {
						d.props[pid] = edge
					}
					continue
				}
				d.props[pid] = edge
			}
		}
		for _, v := range a.Msg.GetMessages(wire.Assembly_CustomEnumData) {
			id, _ := v.GetVar(wire.EnumType_TypeID)
			if id != 0 {
				d.enumPaths[id] = a.Path
			}
		}
		for _, v := range a.Msg.GetMessages(wire.Assembly_CustomEventData) {
			id, _ := v.GetVar(wire.CustomEvent_ID)
			if id != 0 {
				d.eventPaths[id] = a.Path
			}
		}
	}
	return d, bag
}

func sortedIDs(set map[uint64]bool) []uint64 {
	if len(set) == 0 {
		return nil
	}
	out := make([]uint64, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// GraphRow merges one graph's facts and wire evidence into its
// manifest row (V1 dependencyIndex.graphRow): sourced facts are
// validated against the index (undeclared events, unbound or
// wrong-owner properties are errors), then the wire message is
// visited under role discipline — type-space ID fields, Rule
// event types, and boxed Int64 operands only where an
// OPERAND role (prop/event at a caller position) says so.
// Numbers in any other position (int literals, opcodes) never
// become dependencies: that was the V3 P0-A false-positive bug.
func (d *Index) GraphRow(g *wire.Msg, facts *GraphFacts, roles map[uint64]OperandRole) (DependencyRow, *contract.Bag) {
	bag := &contract.Bag{}
	row := DependencyRow{}
	floor := uint64(dialect.IDFloor)
	comps := map[uint64]bool{}
	enums := map[uint64]bool{}
	events := map[uint64]bool{}
	props := map[uint64]map[uint64]bool{}

	addProperty := func(id, owner uint64) {
		// Native stable properties have a signed mirror
		// identity; they bind but stay out of PartialPropItems.
		if int64(id) < 0 && owner == 0 && d.propertyNames[id] != "" {
			return
		}
		p, ok := d.props[id]
		if !ok || (owner != 0 && owner != p.owner) {
			bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{},
				"property operand %d does not bind to owner %d", id, owner)
			return
		}
		if p.owner >= floor {
			comps[p.owner] = true
		}
		if props[p.owner] == nil {
			props[p.owner] = map[uint64]bool{}
		}
		props[p.owner][id] = true
	}

	if facts != nil {
		for id := range facts.Events {
			if _, known := d.eventPaths[id]; !known {
				bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "source event %d has no declaration", id)
				continue
			}
			events[id] = true
		}
		for p := range facts.Properties {
			if p.Owner == 0 {
				bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "unbound owner of source property %d", p.ID)
				continue
			}
			addProperty(p.ID, p.Owner)
		}
		for id := range facts.Enums {
			if id >= floor {
				enums[id] = true
			}
		}
		for id := range facts.Components {
			if id >= floor {
				_, isComp := d.compPaths[id]
				_, isEnum := d.enumPaths[id]
				if isComp || isEnum {
					comps[id] = true
				}
			}
		}
	}

	var visit func(m *wire.Msg, parent OperandRole)
	visit = func(m *wire.Msg, parent OperandRole) {
		if m == nil {
			return
		}
		if m.Kind == wire.MsgRule {
			if id, ok := m.GetVar(wire.Rule_EventType); ok {
				if _, known := d.eventPaths[id]; known {
					events[id] = true
				}
			}
		}
		var op uint64
		if m.Kind == wire.MsgFuncCaller {
			op, _ = m.GetVar(wire.FuncCaller_Type)
		}
		fields := make([]wire.Field, 0, len(m.V))
		for f := range m.V {
			fields = append(fields, f)
		}
		sort.Slice(fields, func(i, j int) bool { return fields[i].Num() < fields[j].Num() })
		for _, f := range fields {
			space, isID := wire.IDSpaceOf(f)
			for i, v := range m.Values(f) {
				childRole := parent
				if mv, isMsg := v.(wire.MessageValue); isMsg {
					if m.Kind == wire.MsgFuncCaller {
						childRole = OperandRole{}
						if f == wire.FuncCaller_Params {
							if special, ok := roles[op]; ok && special.Position == i {
								childRole = special
							}
						}
					}
					visit(mv.Msg, childRole)
					continue
				}
				var numbers []uint64
				switch value := v.(type) {
				case wire.VarintValue:
					numbers = []uint64{uint64(value)}
				case wire.PackedValue:
					numbers = []uint64(value)
				default:
					continue
				}
				for _, id := range numbers {
					if isID && space == wire.IDSpaceType {
						if _, known := d.compPaths[id]; known && id >= floor {
							comps[id] = true
						}
					}
					if m.Kind != wire.MsgVarValue || f != wire.VarValue_Int64Value {
						continue
					}
					switch parent.Space {
					case SpaceProp:
						addProperty(id, 0)
					case SpaceEvent:
						if _, ok := d.eventPaths[id]; !ok {
							bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "event operand %d has no declaration", id)
						} else {
							events[id] = true
						}
					}
				}
			}
		}
	}
	visit(g, OperandRole{})

	row.ComponentItems = sortedIDs(comps)
	row.EnumItems = sortedIDs(enums)
	row.EventItems = sortedIDs(events)
	for owner, ps := range props {
		if row.PartialPropItems == nil {
			row.PartialPropItems = map[string][]uint64{}
		}
		row.PartialPropItems[strconv.FormatUint(owner, 10)] = sortedIDs(ps)
	}
	for _, group := range []struct {
		ids   []uint64
		paths map[uint64]string
	}{
		{row.ComponentItems, d.compPaths},
		{row.EnumItems, d.enumPaths},
		{row.EventItems, d.eventPaths},
	} {
		for _, id := range group.ids {
			if path := group.paths[id]; path != "" {
				gid, err := GraphID(d.editor, path)
				if err != nil {
					bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{Path: path}, "dependency script ID: %v", err)
					continue
				}
				row.Scripts = append(row.Scripts, gid)
			}
		}
	}
	sort.Strings(row.Scripts)
	row.Scripts = dedupeStrings(row.Scripts)
	return row, bag
}

func dedupeStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := in[:1]
	for _, s := range in[1:] {
		if s != out[len(out)-1] {
			out = append(out, s)
		}
	}
	return out
}

// ValidateRows re-checks a finished manifest's property rows
// against this index (V1 validatePropertyRows): a row can never
// re-home a property to an unrelated owner after the fact.
func (d *Index) ValidateRows(m ScriptManifest) *contract.Bag {
	bag := &contract.Bag{}
	owners := make([]string, 0, len(m.ScriptDepend))
	for g := range m.ScriptDepend {
		owners = append(owners, g)
	}
	sort.Strings(owners)
	for _, graph := range owners {
		row := m.ScriptDepend[graph]
		keys := make([]string, 0, len(row.PartialPropItems))
		for k := range row.PartialPropItems {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, ownerKey := range keys {
			ownerID, err := strconv.ParseUint(ownerKey, 10, 64)
			if err != nil || strconv.FormatUint(ownerID, 10) != ownerKey {
				bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "%s: invalid property owner key %q", graph, ownerKey)
				continue
			}
			for _, pid := range row.PartialPropItems[ownerKey] {
				edge, ok := d.props[pid]
				if !ok || edge.owner != ownerID {
					bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "%s: PropID %d does not belong to %d", graph, pid, ownerID)
				}
			}
		}
	}
	return bag
}

// ManifestInput carries the session-computed manifest edges
// the builder cannot derive from wire alone (Phase 6 seam,
// V1 bundle.go imports/modules): library module names for
// ModuleDepend, and per-graph project imports (source path ->
// imported source paths) that become ScriptDepend Scripts
// BlobIDs. Nil means no import edges.
type ManifestInput struct {
	ModuleDepend  []string
	ScriptImports map[string][]string
	// EnumIDs maps element-enum type name -> numeric enum ID
	// (stock manifest key shape). Types absent here keep the
	// by-name key (recorded Phase 5 drift for hermetic calls).
	EnumIDs map[string]uint64
}

// BuildManifest assembles the ScriptManifest from per-graph
// rows (V1 bundle.go manifest section): GraphID2Path for every
// graph, ScriptDepend only for non-empty rows (import edges
// from in count), force-export for static graphs with
// listeners, ModuleDepend from in, and element-enum values
// merged program-wide from facts (values JSON-sorted like V1).
func BuildManifest(files []*ir.File, graphs []emit.EmittedGraph, rows map[string]DependencyRow, factsByFile map[string]*GraphFacts, ed *toolchain.EditorSnapshot, in *ManifestInput) (*ScriptManifest, *contract.Bag) {
	bag := &contract.Bag{}
	m := NewScriptManifest()
	byPath := map[string]*ir.File{}
	for _, f := range files {
		if f != nil {
			byPath[f.Path] = f
		}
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
		row := rows[g.Path]
		if in != nil {
			for _, imp := range in.ScriptImports[g.Path] {
				impID, err := GraphID(ed, imp)
				if err != nil {
					bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{Path: g.Path}, "import graph ID for %s: %v", imp, err)
					continue
				}
				if !containsString(row.Scripts, impID) {
					row.Scripts = append(row.Scripts, impID)
				}
			}
			sort.Strings(row.Scripts)
		}
		if rowNonEmpty(row) {
			m.ScriptDepend[id] = row
		}
		if f := byPath[g.Path]; f != nil && f.Graph != nil && f.Graph.Static && len(f.Graph.Events) > 0 {
			m.ForceExportScripts[id] = []string{id}
		}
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
				key = strconv.FormatUint(id, 10)
			}
		}
		m.ElementEnumValueIDs[key] = data
	}
	return m, bag
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func rowNonEmpty(r DependencyRow) bool {
	return len(r.Scripts) > 0 || len(r.ComponentItems) > 0 ||
		len(r.PartialPropItems) > 0 || len(r.EnumItems) > 0 || len(r.EventItems) > 0
}
