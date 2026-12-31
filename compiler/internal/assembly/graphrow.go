package assembly

import (
	"slices"
	"sort"
	"strconv"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/wire"
)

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
	sets := newRowSets()
	d.addFacts(sets, facts, bag)

	var visit func(m *wire.Msg, parent OperandRole)
	visit = func(m *wire.Msg, parent OperandRole) {
		if m == nil {
			return
		}
		if m.Kind == wire.MsgRule {
			if idU, ok := m.GetVar(wire.Rule_EventType); ok {
				id := dialect.IDFromUint64(idU)
				if _, known := d.eventPaths[id]; known {
					sets.events[id] = true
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
				for _, idU := range numbers {
					id := dialect.IDFromUint64(idU)
					if isID && space == wire.IDSpaceType {
						if _, known := d.compPaths[id]; known && id.IsAllocated() {
							sets.comps[id] = true
						}
					}
					if m.Kind != wire.MsgVarValue || f != wire.VarValue_Int64Value {
						continue
					}
					switch parent.Space {
					case SpaceProp:
						d.addProperty(sets, bag, id, 0)
					case SpaceEvent:
						if _, ok := d.eventPaths[id]; !ok {
							bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "event operand %d has no declaration", idU)
						} else {
							sets.events[id] = true
						}
					}
				}
			}
		}
	}
	visit(g, OperandRole{})

	row.ComponentItems = sortedIDValues(sets.comps)
	row.EnumItems = sortedIDValues(sets.enums)
	row.EventItems = sortedIDValues(sets.events)
	for owner, ps := range sets.props {
		if row.PartialPropItems == nil {
			row.PartialPropItems = map[string][]uint64{}
		}
		row.PartialPropItems[strconv.FormatInt(int64(owner), 10)] = sortedIDValues(ps)
	}
	for _, group := range []struct {
		ids   []uint64
		paths map[dialect.ID]string
	}{
		{row.ComponentItems, d.compPaths},
		{row.EnumItems, d.enumPaths},
		{row.EventItems, d.eventPaths},
	} {
		for _, id := range group.ids {
			if path := group.paths[dialect.IDFromUint64(id)]; path != "" {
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
	row.Scripts = slices.Compact(row.Scripts)
	return row, bag
}

// rowSets accumulates one graph row's dependency sets while
// its facts and wire evidence are merged (tour T9: extracted
// from GraphRow's closures so the facts pass and the wire
// visit share one declared shape).
type rowSets struct {
	comps  map[dialect.ID]bool
	enums  map[dialect.ID]bool
	events map[dialect.ID]bool
	props  map[dialect.ID]map[dialect.ID]bool
}

func newRowSets() *rowSets {
	return &rowSets{
		comps:  map[dialect.ID]bool{},
		enums:  map[dialect.ID]bool{},
		events: map[dialect.ID]bool{},
		props:  map[dialect.ID]map[dialect.ID]bool{},
	}
}

// addFacts validates sourced facts against the index and
// folds them into the row sets (undeclared events and
// unbound/wrong-owner properties are errors).
func (d *Index) addFacts(sets *rowSets, facts *GraphFacts, bag *contract.Bag) {
	if facts == nil {
		return
	}
	for id := range facts.Events {
		if _, known := d.eventPaths[id]; !known {
			bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "source event %d has no declaration", id)
			continue
		}
		sets.events[id] = true
	}
	for p := range facts.Properties {
		if p.Owner == 0 {
			bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "unbound owner of source property %d", p.ID)
			continue
		}
		d.addProperty(sets, bag, p.ID, p.Owner)
	}
	for id := range facts.Enums {
		if id.IsAllocated() {
			sets.enums[id] = true
		}
	}
	for id := range facts.Components {
		if id.IsAllocated() {
			_, isComp := d.compPaths[id]
			_, isEnum := d.enumPaths[id]
			if isComp || isEnum {
				sets.comps[id] = true
			}
		}
	}
}

// addProperty validates one property operand against the
// index and records it under its owner.
func (d *Index) addProperty(sets *rowSets, bag *contract.Bag, id, owner dialect.ID) {
	// Native stable properties have a signed mirror
	// identity; they bind but stay out of PartialPropItems.
	if id < 0 && owner == 0 && d.propertyNames[id] != "" {
		return
	}
	p, ok := d.props[id]
	if !ok || (owner != 0 && owner != p.owner) {
		bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{},
			"property operand %d does not bind to owner %d", id, owner)
		return
	}
	if p.owner.IsAllocated() {
		sets.comps[p.owner] = true
	}
	if sets.props[p.owner] == nil {
		sets.props[p.owner] = map[dialect.ID]bool{}
	}
	sets.props[p.owner][id] = true
}
