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
