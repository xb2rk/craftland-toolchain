package compiler

// Declaration dependency closure and per-graph manifest rows.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	wire "craftland/compiler/internal/compwire"
)

type dependencyRow struct {
	Scripts          []string
	ComponentItems   []uint64
	PartialPropItems map[string][]uint64
	EnumItems        []uint64
	EventItems       []uint64
}

type scriptManifest struct {
	ScriptDepend        map[string]dependencyRow
	ModuleDepend        []string
	ForceExportScripts  map[string][]string
	GraphID2Path        map[string]string
	ElementEnumValueIDs map[string]json.RawMessage
}

type bundleBuilder struct {
	editor                    *editorSnapshot
	alloc                     *allocResult
	graphs, assemblies        map[string]*wire.Msg // source-relative keys
	graphBytes, assemblyBytes map[string][]byte
	manifest                  scriptManifest
	bindings                  bindings
	diagnostics               map[string]bool
	root                      string
	sourceDigests             map[string]string
}

type propertyEdge struct {
	owner           uint64
	name, ownerName string
}

type dependencyIndex struct {
	props                            map[uint64]propertyEdge
	compPaths, enumPaths, eventPaths map[uint64]string
	propertyNames                    map[uint64]string
}

type boundProperty struct {
	owner, id uint64
}

type graphFacts struct {
	enums      map[uint64]bool
	events     map[uint64]bool
	elements   map[uint64]map[any]bool
	components map[uint64]bool
	properties map[boundProperty]bool
}

func (a *allocResult) graphFacts(file string) *graphFacts {
	if a.facts == nil {
		return nil
	}
	f := a.facts[file]
	if f == nil {
		f = newGraphFacts()
		a.facts[file] = f
	}
	return f
}

func newGraphFacts() *graphFacts {
	return &graphFacts{
		enums: map[uint64]bool{}, events: map[uint64]bool{}, elements: map[uint64]map[any]bool{},
		components: map[uint64]bool{}, properties: map[boundProperty]bool{},
	}
}

func (f *graphFacts) recordEnum(op typedOperand, unqualified bool) {
	if f == nil || (op.enumLocal == 0 && op.elementEnum == 0) {
		return
	}
	if op.enumLocal != 0 {
		f.enums[op.enumLocal] = true
		// Resolving a bare type name in an expression also records the
		// type load. A declaration annotation or a qualified enum lookup
		// does not go through that stock identifier path.
		if unqualified {
			f.components[op.enumLocal] = true
		}
	}
	if op.elementEnum != 0 && int64(op.elementEnum) > 0 {
		var value any = op.enum.integer
		if op.enum.isString {
			value = op.enum.str
		}
		if f.elements[op.elementEnum] == nil {
			f.elements[op.elementEnum] = map[any]bool{}
		}
		f.elements[op.elementEnum][value] = true
	}
}

func buildDependencyIndex(asms map[string]*wire.Msg, e *editorSnapshot, ids bindings) (dependencyIndex, error) {
	d := dependencyIndex{
		props: map[uint64]propertyEdge{}, compPaths: map[uint64]string{},
		enumPaths: map[uint64]string{}, eventPaths: map[uint64]string{},
		propertyNames: ids[propSpace],
	}
	for _, id := range e.components {
		d.compPaths[id] = ""
	}
	for _, signature := range e.events {
		d.eventPaths[signature.id] = ""
	}
	for id, p := range e.props {
		d.props[id] = propertyEdge{p.owner, p.name, p.component}
		d.compPaths[p.owner] = ""
	}
	for id := range e.enumTypes {
		d.enumPaths[id] = ""
	}
	for file, asm := range asms {
		tree := wire.MsgFirst(asm, wire.AssemblyFieldCustomTypeMap)
		for _, c := range wire.MsgList(tree, wire.TypeTreeFieldComponents) {
			owner, _ := wire.MsgVar(c, wire.TypeCompFieldID)
			if ids[tupleSpace][owner] != "" {
				continue
			}
			d.compPaths[owner] = file
			for _, pid := range wire.MsgPacked(c, wire.TypeCompFieldProps) {
				ownerName := ids[typeSpace][owner]
				name, ok := strings.CutPrefix(ids[propSpace][pid], ownerName+".")
				if old, dup := d.props[pid]; !ok || (dup && (old.owner != owner || old.name != name)) {
					return d, fmt.Errorf("conflicting property binding %d for component %s", pid, ownerName)
				}
				d.props[pid] = propertyEdge{owner, name, ownerName}
			}
		}
		for _, v := range wire.MsgList(asm, 2) {
			id, _ := wire.MsgVar(v, wire.EnumTypeFieldTypeID)
			d.enumPaths[id] = file
		}
		for _, v := range wire.MsgList(asm, wire.AssemblyFieldCustomEventData) {
			id, _ := wire.MsgVar(v, wire.CustomEventFieldID)
			d.eventPaths[id] = file
		}
	}
	return d, nil
}

func (d dependencyIndex) graphRow(g *wire.Msg, roles map[uint64]operandRole, e *editorSnapshot, facts *graphFacts) (dependencyRow, error) {
	row := dependencyRow{}
	comps, enums, events := map[uint64]bool{}, map[uint64]bool{}, map[uint64]bool{}
	props := map[uint64]map[uint64]bool{}
	addProperty := func(id, owner uint64) error {
		// Native stable properties have a signed mirror identity. They
		// still need a binding, but are outside PartialPropItems.
		if int64(id) < 0 && owner == 0 && d.propertyNames[id] != "" {
			return nil
		}
		p, ok := d.props[id]
		if !ok || owner != 0 && owner != p.owner {
			return fmt.Errorf("property operand %d does not bind to owner %d", id, owner)
		}
		if p.owner >= e.profile.Profile.Floor {
			comps[p.owner] = true
		}
		if props[p.owner] == nil {
			props[p.owner] = map[uint64]bool{}
		}
		props[p.owner][id] = true
		return nil
	}
	var visit func(*wire.Msg, string, operandRole) error
	if facts != nil {
		for id := range facts.events {
			if _, known := d.eventPaths[id]; !known {
				return row, fmt.Errorf("source event %d has no declaration", id)
			}
			events[id] = true
		}
		for p := range facts.properties {
			if p.owner == 0 {
				return row, fmt.Errorf("unbound owner of source property %d", p.id)
			}
			if err := addProperty(p.id, p.owner); err != nil {
				return row, err
			}
		}
		for id := range facts.enums {
			if id >= e.profile.Profile.Floor {
				enums[id] = true
			}
		}
		for id := range facts.components {
			if id >= e.profile.Profile.Floor {
				_, component := d.compPaths[id]
				_, enum := d.enumPaths[id]
				if component || enum {
					comps[id] = true
				}
			}
		}
	}
	visit = func(m *wire.Msg, schema string, parent operandRole) error {
		if m == nil {
			return nil
		}
		if schema == "Rule" {
			id, _ := wire.MsgVar(m, wire.RuleFieldEventType)
			if _, known := d.eventPaths[id]; known {
				events[id] = true
			}
		}
		op, _ := wire.MsgVar(m, wire.FuncCallerFieldType)
		for field, vs := range m.V {
			k := fieldKey{schema, field}
			for i, v := range vs {
				var numbers []uint64
				switch value := v.(type) {
				case *wire.Msg:
					role := parent
					if schema == "FuncCaller" {
						role = operandRole{}
						if special, ok := roles[op]; ok && field == wire.FuncCallerFieldParams && special.Position == i {
							role = special
						}
					}
					if err := visit(value, wire.Schemas[schema][field].Sub, role); err != nil {
						return err
					}
				case uint64:
					numbers = []uint64{value}
				case []uint64:
					numbers = value
				}
				for _, id := range numbers {
					if idFields[k] == typeSpace {
						if _, known := d.compPaths[id]; known && id >= e.profile.Profile.Floor {
							comps[id] = true
						}
					}
					if schema != "VarValue" || field != wire.VarValueFieldInt64Value {
						continue
					}
					switch parent.Space {
					case "prop":
						if err := addProperty(id, 0); err != nil {
							return err
						}
					case "event":
						if _, ok := d.eventPaths[id]; !ok {
							return fmt.Errorf("event operand %d has no declaration", id)
						}
						events[id] = true
					}
				}
			}
		}
		return nil
	}
	if err := visit(g, "Graph", operandRole{}); err != nil {
		return row, err
	}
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
		{row.ComponentItems, d.compPaths}, {row.EnumItems, d.enumPaths}, {row.EventItems, d.eventPaths},
	} {
		for _, id := range group.ids {
			if path := group.paths[id]; path != "" {
				gid, err := e.blobID(path)
				if err != nil {
					return row, err
				}
				row.Scripts = append(row.Scripts, gid)
			}
		}
	}
	slices.Sort(row.Scripts)
	row.Scripts = slices.Compact(row.Scripts)
	return row, nil
}

func sortedIDs(m map[uint64]bool) []uint64 {
	var ids []uint64
	for id := range m {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func newManifest() scriptManifest {
	return scriptManifest{
		ScriptDepend: map[string]dependencyRow{}, GraphID2Path: map[string]string{},
		ForceExportScripts: map[string][]string{}, ElementEnumValueIDs: map[string]json.RawMessage{},
	}
}
