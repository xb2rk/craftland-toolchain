package assembly

import (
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
	comps := map[dialect.ID]bool{}
	enums := map[dialect.ID]bool{}
	events := map[dialect.ID]bool{}
	props := map[dialect.ID]map[dialect.ID]bool{}

	addProperty := func(id, owner dialect.ID) {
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
			comps[p.owner] = true
		}
		if props[p.owner] == nil {
			props[p.owner] = map[dialect.ID]bool{}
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
			if id.IsAllocated() {
				enums[id] = true
			}
		}
		for id := range facts.Components {
			if id.IsAllocated() {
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
			if idU, ok := m.GetVar(wire.Rule_EventType); ok {
				id := dialect.IDFromUint64(idU)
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
				for _, idU := range numbers {
					id := dialect.IDFromUint64(idU)
					if isID && space == wire.IDSpaceType {
						if _, known := d.compPaths[id]; known && id.IsAllocated() {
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
							bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "event operand %d has no declaration", idU)
						} else {
							events[id] = true
						}
					}
				}
			}
		}
	}
	visit(g, OperandRole{})

	row.ComponentItems = sortedIDValues(comps)
	row.EnumItems = sortedIDValues(enums)
	row.EventItems = sortedIDValues(events)
	for owner, ps := range props {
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
