package assembly

import (
	"sort"
	"strconv"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

type propertyEdge struct {
	owner           dialect.ID
	name, ownerName string
}

// Index is the dependency index built from emitted assemblies
// plus the editor tier (V1 buildDependencyIndex output). It is
// immutable after construction; GraphRow merges per-graph
// facts into it.
type Index struct {
	props                            map[dialect.ID]propertyEdge
	compPaths, enumPaths, eventPaths map[dialect.ID]string
	propertyNames                    map[dialect.ID]string
	editor                           *toolchain.EditorSnapshot
}

// SymbolTables are the frozen numeric<->identity joins for the
// assembly stage, built once per compile by session from the
// frozen allocator + registry (D5: the single join construction;
// facts, index, manifest and validate all read these tables
// instead of re-resolving through reg/al per call site).
type SymbolTables struct {
	// ByNumber maps numeric ID -> declaration identity,
	// allocated ID preferred (the manifest/validate join space).
	ByNumber map[dialect.ID]sema.SymbolID
	// Joined maps declaration identity -> preferred number:
	// joined wire ID when one exists (builtin/editor parts keep
	// stock identity), else the allocated ID. This is the
	// preference facts recording has always used.
	Joined map[sema.SymbolID]dialect.ID
	// Wire maps declaration identity -> joined stock wire ID
	// only (no allocation fallback).
	Wire map[sema.SymbolID]dialect.ID
	// CompByNameOrigin maps (origin, component name) to the
	// first component symbol in source order (canonical part
	// lookup for split components).
	CompByNameOrigin map[compOriginKey]sema.SymbolID
}

type compOriginKey struct {
	origin sema.Origin
	name   string
}

// BuildSymbolTables resolves every declaration in reg to its
// frozen numeric IDs in one pass. Field members join through
// SpaceProp (SpaceForKind covers top-level kinds only). A nil
// registry yields empty (non-nil) tables.
func BuildSymbolTables(reg *sema.Registry, al *alloc.Allocator) SymbolTables {
	t := SymbolTables{
		ByNumber:         map[dialect.ID]sema.SymbolID{},
		Joined:           map[sema.SymbolID]dialect.ID{},
		Wire:             map[sema.SymbolID]dialect.ID{},
		CompByNameOrigin: map[compOriginKey]sema.SymbolID{},
	}
	if reg == nil {
		return t
	}
	for _, sym := range reg.Symbols() {
		if sym.ID.Kind == sema.KindComponent {
			k := compOriginKey{origin: sym.ID.Origin, name: sym.ID.Name}
			if _, dup := t.CompByNameOrigin[k]; !dup {
				t.CompByNameOrigin[k] = sym.ID
			}
		}
		space, ok := sema.SpaceForKind(sym.ID.Kind)
		if !ok {
			if sym.ID.Kind != sema.KindField {
				continue
			}
			space = alloc.SpaceProp
		}
		var allocID dialect.ID
		hasAlloc := false
		if al != nil {
			allocID, hasAlloc = al.IDFor(space, sym.ID.String())
		}
		wireID, hasWire := reg.WireID(sym.ID)
		if hasWire {
			t.Wire[sym.ID] = wireID
			t.Joined[sym.ID] = wireID
		} else if hasAlloc {
			t.Joined[sym.ID] = allocID
		}
		if hasAlloc {
			t.ByNumber[allocID] = sym.ID
		} else if hasWire {
			// Stock parts carry joined wire IDs, never allocations.
			t.ByNumber[wireID] = sym.ID
		}
	}
	return t
}

// DerivedNames snapshots the allocator's frozen derived table
// as ID -> structural key for validate (D6: validate receives
// frozen data built here, never a live allocator view).
func DerivedNames(al *alloc.Allocator) map[dialect.ID]string {
	out := map[dialect.ID]string{}
	if al == nil {
		return out
	}
	for _, dt := range al.DerivedTypes() {
		out[dt.ID] = dt.Key
	}
	return out
}

// DerivedFuncNames snapshots the allocator's frozen
// func-derived table as ID -> func-class key. Func shapes
// carry no declare-16 assembly entry, so the generics binder
// resolves them only through this caller-supplied table
// (stock probe 2026-12-30: Map<func(int) int, int> fields).
func DerivedFuncNames(al *alloc.Allocator) map[dialect.ID]string {
	out := map[dialect.ID]string{}
	if al == nil {
		return out
	}
	for _, dt := range al.DerivedTypes() {
		if dt.Kind == alloc.DerivedFunc {
			out[dt.ID] = dt.Key
		}
	}
	return out
}

// BindingNames returns the id -> declaration-name table the
// generics binder resolves type arguments against (V1's
// TypeSpace text join): every allocated (non-field) symbol by
// bare name, over caller-supplied pin names. The caller owns
// pin/erased entries; BindAssemblyGenerics fills erased
// families itself.
func BindingNames(nums map[dialect.ID]sema.SymbolID) map[dialect.ID]string {
	out := map[dialect.ID]string{}
	for id, sym := range nums {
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
// tables supplies the typed name joins (member symbol for a
// prop ID, tuple detection for an owner ID) from the frozen
// SymbolTables session built once; a zero SymbolTables serves
// hermetic hand-built assemblies (edges carry no names and
// conflict checks reduce to owner comparison).
func BuildIndex(asms []emit.EmittedAssembly, ed *toolchain.EditorSnapshot, tables SymbolTables) (*Index, *contract.Bag) {
	bag := &contract.Bag{}
	d := &Index{
		props:         map[dialect.ID]propertyEdge{},
		compPaths:     map[dialect.ID]string{},
		enumPaths:     map[dialect.ID]string{},
		eventPaths:    map[dialect.ID]string{},
		propertyNames: map[dialect.ID]string{},
		editor:        ed,
	}
	// Typed joins: numeric ID -> declaration identity.
	numToSym := tables.ByNumber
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
	for sym, id := range tables.Joined {
		if sym.Kind != sema.KindField || id >= 0 {
			continue
		}
		// The declaring part may be a split continuation:
		// the canonical component symbol (first part in the
		// origin) carries the joined ID, not the member's
		// own module.
		ownerSym, ok := tables.CompByNameOrigin[compOriginKey{origin: sym.Origin, name: sym.Owner}]
		if !ok {
			continue
		}
		ownerID, ok := tables.Joined[ownerSym]
		if !ok {
			continue
		}
		d.props[id] = propertyEdge{owner: ownerID, name: sym.Name, ownerName: sym.Owner}
	}
	if ed != nil {
		for _, id := range ed.Components {
			d.compPaths[id] = ""
		}
		for _, ev := range ed.Events {
			if ev.ID != 0 {
				d.eventPaths[ev.ID] = ""
			}
		}
		for id, p := range ed.Props {
			d.props[id] = propertyEdge{owner: p.OwnerID, name: p.Name, ownerName: p.Component}
			d.compPaths[p.OwnerID] = ""
			if p.Component != "" {
				d.propertyNames[id] = p.Component + "." + p.Name
			}
		}
		for id := range ed.EnumTypes {
			d.enumPaths[id] = ""
		}
	}
	for _, a := range asms {
		if a.Msg == nil {
			continue
		}
		tree := a.Msg.GetMessage(wire.Assembly_CustomTypeMap)
		for _, c := range tree.GetMessages(wire.TypeTree_Components) {
			ownerU, _ := c.GetVar(wire.TypeComp_ID)
			owner := dialect.IDFromUint64(ownerU)
			if sym, ok := numToSym[owner]; ok && sym.Kind == sema.KindTuple {
				continue
			}
			d.compPaths[owner] = a.Path
			for _, pidU := range c.GetPacked(wire.TypeComp_Props) {
				pid := dialect.IDFromUint64(pidU)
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
			idU, _ := v.GetVar(wire.EnumType_TypeID)
			if idU != 0 {
				d.enumPaths[dialect.IDFromUint64(idU)] = a.Path
			}
		}
		for _, v := range a.Msg.GetMessages(wire.Assembly_CustomEventData) {
			idU, _ := v.GetVar(wire.CustomEvent_ID)
			if idU != 0 {
				d.eventPaths[dialect.IDFromUint64(idU)] = a.Path
			}
		}
	}
	return d, bag
}

// sortedIDValues returns the set's IDs in manifest order:
// sorted by wire varint value (the historical uint64 ordering
// manifest bytes have always used), converted to the manifest
// JSON number shape.
func sortedIDValues(set map[dialect.ID]bool) []uint64 {
	if len(set) == 0 {
		return nil
	}
	ids := make([]dialect.ID, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].Uint64() < ids[j].Uint64() })
	out := make([]uint64, len(ids))
	for i, id := range ids {
		out[i] = id.Uint64()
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
			ownerNum, err := strconv.ParseInt(ownerKey, 10, 64)
			ownerID := dialect.ID(ownerNum)
			if err != nil || strconv.FormatInt(ownerNum, 10) != ownerKey {
				bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "%s: invalid property owner key %q", graph, ownerKey)
				continue
			}
			for _, pid := range row.PartialPropItems[ownerKey] {
				edge, ok := d.props[dialect.IDFromUint64(pid)]
				if !ok || edge.owner != ownerID {
					bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "%s: PropID %d does not belong to %d", graph, pid, ownerID)
				}
			}
		}
	}
	return bag
}
