package assembly

import (
	"sort"

	"craftland/compiler-v3/internal/toolchain"
	"craftland/compiler-v3/internal/wire"
)

const projectIDFloor = 100000

type Ownership struct {
	Components map[uint64]struct{}
	Enums      map[uint64]struct{}
	Events     map[uint64]struct{}
	Props      map[uint64]uint64 // propID -> owner component ID
}

func NewOwnership(gen *toolchain.Generation) Ownership {
	o := Ownership{Components: map[uint64]struct{}{}, Enums: map[uint64]struct{}{}, Events: map[uint64]struct{}{}, Props: map[uint64]uint64{}}
	if gen == nil {
		return o
	}
	if ed := gen.Editor; ed != nil {
		for _, id := range ed.Components {
			if id != 0 {
				o.Components[id] = struct{}{}
			}
		}
		for _, ev := range ed.Events {
			if ev.ID != 0 {
				o.Events[ev.ID] = struct{}{}
			}
		}
		for id, p := range ed.Props {
			if id != 0 {
				o.Props[id] = p.OwnerID
				if p.OwnerID != 0 {
					o.Components[p.OwnerID] = struct{}{}
				}
			}
		}
		for _, id := range ed.EnumIDs {
			if id != 0 {
				o.Enums[id] = struct{}{}
			}
		}
		for id := range ed.EnumTypes {
			if id != 0 {
				o.Enums[id] = struct{}{}
			}
		}
		// Editor types can be components or enums; keep them visible as both
		// only through type classification when not already known. Store in
		// enums/components via explicit maps above; Types used as fallback below.
		for _, id := range ed.Types {
			if id == 0 {
				continue
			}
			// if it's a known enum, keep enum; if known component keep component;
			// unknown category: mark as enum+component candidate? no, too noisy.
		}
	}
	if m := gen.Mirror; m != nil {
		for _, id := range m.EnumsByName {
			if id > 0 {
				o.Enums[uint64(id)] = struct{}{}
			}
		}
		// Mirror types may include enums/components; don't guess category.
	}
	return o
}

// CollectGraphDeps walks a graph wire message and classifies referenced IDs
// into manifest dependency buckets. Classification uses wire IDFieldSpaces
// (typed schema metadata) and ownership maps. Unknown IDs are ignored to
// avoid literal false positives.
func CollectGraphDeps(graph *wire.Msg, own Ownership) (components, enums, events []uint64, partial map[uint64][]uint64) {
	compSet := map[uint64]struct{}{}
	enumSet := map[uint64]struct{}{}
	eventSet := map[uint64]struct{}{}
	partialSet := map[uint64]map[uint64]struct{}{}

	addTypeID := func(id uint64) {
		if id == 0 || id < projectIDFloor {
			return
		}
		if _, ok := own.Components[id]; ok {
			compSet[id] = struct{}{}
			return
		}
		if _, ok := own.Enums[id]; ok {
			enumSet[id] = struct{}{}
		}
	}
	addEvent := func(id uint64) {
		if id == 0 {
			return
		}
		eventSet[id] = struct{}{}
	}
	addProp := func(id uint64) {
		owner, ok := own.Props[id]
		if !ok {
			return
		}
		if owner >= projectIDFloor {
			compSet[owner] = struct{}{}
		}
		if partialSet[owner] == nil {
			partialSet[owner] = map[uint64]struct{}{}
		}
		partialSet[owner][id] = struct{}{}
	}

	var walkMsg func(*wire.Msg, string)
	walkMsg = func(m *wire.Msg, schema string) {
		if m == nil {
			return
		}
		sch := wire.Schemas[schema]
		idSpaces := wire.IDFieldSpaces[schema]
		for field, values := range m.V {
			spec := sch[field]
			space := idSpaces[field]
			for _, v := range values {
				switch x := v.(type) {
				case *wire.Msg:
					walkMsg(x, spec.Sub)
				case uint64:
					classifyValue(schema, field, space, x, own, addTypeID, addEvent, addProp)
				case []uint64:
					for _, id := range x {
						classifyValue(schema, field, space, id, own, addTypeID, addEvent, addProp)
					}
				}
			}
		}
	}
	walkMsg(graph, schemaGraph)

	components = sortedU64Set(compSet)
	enums = sortedU64Set(enumSet)
	events = sortedU64Set(eventSet)
	if len(partialSet) > 0 {
		partial = make(map[uint64][]uint64, len(partialSet))
		for owner, set := range partialSet {
			partial[owner] = sortedU64Set(set)
		}
	}
	return components, enums, events, partial
}

const (
	schemaGraph = "Graph"

	idSpaceType          = "type"
	idSpaceOwnerProperty = "owner.property"
	idSpaceEvent         = "event"
)

func classifyValue(schema string, field int, space string, id uint64, own Ownership, addTypeID, addEvent, addProp func(uint64)) {
	if id == 0 {
		return
	}
	switch space {
	case idSpaceEvent:
		addEvent(id)
		return
	case idSpaceType:
		// VarValue.Int64Value carries mixed payloads (literals and IDs).
		// Only classify when the ID is known to ownership to avoid literal false positives.
		if schema == "VarValue" && field == wire.VarValueFieldInt64Value {
			if _, ok := own.Props[id]; ok {
				addProp(id)
				return
			}
			if _, ok := own.Events[id]; ok {
				addEvent(id)
				return
			}
			// components/enums may also appear as typed IDs in other contexts; for Int64Value
			// only accept known component/enum IDs to stay conservative.
			if _, ok := own.Components[id]; ok {
				addTypeID(id)
				return
			}
			if _, ok := own.Enums[id]; ok {
				addTypeID(id)
				return
			}
			return
		}
		addTypeID(id)
		return
	case idSpaceOwnerProperty:
		addProp(id)
		return
	}
	// Fallback: Rule.EventType is unambiguous by field number.
	if schema == "Rule" && field == wire.RuleFieldEventType {
		addEvent(id)
	}
}

func sortedU64Set(m map[uint64]struct{}) []uint64 {
	if len(m) == 0 {
		return nil
	}
	out := make([]uint64, 0, len(m))
	for v := range m {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
