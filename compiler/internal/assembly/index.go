package assembly

import (
	"sort"
	"strconv"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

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
