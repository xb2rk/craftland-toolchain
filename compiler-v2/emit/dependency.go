package emit

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/wire"
)

// ScriptDepend derivation by walking the emitted wire (V1
// emit/dependency.go graphRow + WAR/facts model, inventory §11).
// Stock diverges from V1 in two places and stock wins: graph
// Scripts are pass-major triples over the ordered file set (not
// V1 sort+compact), while assembly rows carry single sorted edges.

// floorID is the reserved/project ID boundary: mirror and editor
// pinned IDs live below it, allocator-issued project IDs at or
// above (V1 Profile.Floor = policy.AllocFloor).
const floorID = 100000

// BoundProperty is one facts-supplement property binding (ID-keyed,
// translated once at the session boundary).
type BoundProperty struct {
	Owner uint64
	ID    uint64
}

// FactsSupplement carries the ID-keyed facts the walk cannot recover
// from wire alone: enum/component/event usage by name in sema has
// already been translated to generation IDs by the caller.
type FactsSupplement struct {
	Enums      []uint64
	Components []uint64
	Events     []uint64
	Properties []BoundProperty
}

// DependencyInput is everything row derivation needs beyond the
// graph blobs themselves.
type DependencyInput struct {
	Lookup    *dialect.Lookup
	PrefixHex string
	// GraphBlobs maps display path -> envelope blobs (one per graph).
	GraphBlobs map[string][][]byte
	// AssemblyBlobs maps display path -> the emitted .fccb envelope.
	AssemblyBlobs map[string][]byte
	// Imports maps display path (graph or header) -> project import
	// display paths in declaration order (single pass).
	Imports map[string][]string
	// Supplements maps graph display path -> facts supplement.
	Supplements map[string]FactsSupplement
	// Seeds are editor/native declared IDs with empty paths.
	SeedCompPaths  []uint64
	SeedEnumPaths  []uint64
	SeedEventPaths []uint64
	SeedProps      map[uint64]PropSeed
}

// PropSeed is one editor/native property binding seed.
type PropSeed struct {
	Owner uint64
	Name  string
}

type dependencyIndex struct {
	props      map[uint64]PropSeed
	compPaths  map[uint64]string
	enumPaths  map[uint64]string
	eventPaths map[uint64]string
}

func (d *dependencyIndex) build(in DependencyInput) []contract.Diagnostic {
	d.props = map[uint64]PropSeed{}
	d.compPaths = map[uint64]string{}
	d.enumPaths = map[uint64]string{}
	d.eventPaths = map[uint64]string{}
	for _, id := range in.SeedCompPaths {
		d.compPaths[id] = ""
	}
	for _, id := range in.SeedEnumPaths {
		d.enumPaths[id] = ""
	}
	for _, id := range in.SeedEventPaths {
		d.eventPaths[id] = ""
	}
	for id, p := range in.SeedProps {
		d.props[id] = p
		d.compPaths[p.Owner] = ""
	}
	var diags []contract.Diagnostic
	for display, blob := range in.AssemblyBlobs {
		inner, err := wire.UnwrapBlob(blob, in.Lookup.ABI().GraphEnvelopeNo)
		if err != nil {
			diags = append(diags, wireDiag("dependency: assembly "+display+": "+err.Error()))
			continue
		}
		fields, err := wire.Decode(inner)
		if err != nil {
			diags = append(diags, wireDiag("dependency: assembly "+display+": "+err.Error()))
			continue
		}
		for _, f := range fields {
			switch uint32(f.No) {
			case 1: // CustomTypeMap
				if f.Wire == wire.WireLen {
					diags = append(diags, d.indexTypeTree(f.Bytes, display)...)
				}
			case 2: // CustomEnumData
				if f.Wire == wire.WireLen {
					if id, ok := msgVarField(f.Bytes, 1); ok {
						d.enumPaths[id] = display
					}
				}
			case 3: // CustomEventData
				if f.Wire == wire.WireLen {
					if id, ok := msgVarField(f.Bytes, 1); ok {
						d.eventPaths[id] = display
					}
				}
			}
		}
	}
	return diags
}

func (d *dependencyIndex) indexTypeTree(data []byte, display string) []contract.Diagnostic {
	fields, err := wire.Decode(data)
	if err != nil {
		return []contract.Diagnostic{wireDiag("dependency: TypeTree " + display + ": " + err.Error())}
	}
	tupleIDs := map[uint64]bool{}
	propNames := map[uint64]string{}
	var comps [][]byte
	for _, f := range fields {
		if f.Wire != wire.WireLen {
			continue
		}
		switch uint32(f.No) {
		case 1: // TypeMap: UgcType {1:Declare, 4:ID, 5:Name}
			declare, dOk := msgVarField(f.Bytes, 1)
			id, iOk := msgVarField(f.Bytes, 4)
			if dOk && iOk && declare == 64 {
				tupleIDs[id] = true
			}
		case 2: // CmpProps: TypeProp {1:ID, 5:Name}
			id, iOk := msgVarField(f.Bytes, 1)
			name, nOk := msgStringField(f.Bytes, 5)
			if iOk && nOk {
				propNames[id] = name
			}
		case 3: // Components: TypeComp {1:ID, 2:Props packed}
			comps = append(comps, f.Bytes)
		}
	}
	var diags []contract.Diagnostic
	for _, c := range comps {
		owner, ok := msgVarField(c, 1)
		if !ok || tupleIDs[owner] {
			continue
		}
		d.compPaths[owner] = display
		props, err := msgPackedField(c, 2)
		if err != nil {
			continue
		}
		for _, pid := range props {
			name := propNames[pid]
			if old, dup := d.props[pid]; dup && (old.Owner != owner || old.Name != name) {
				diags = append(diags, wireDiag(fmt.Sprintf("dependency: conflicting property binding %d in %s", pid, display)))
				continue
			}
			d.props[pid] = PropSeed{Owner: owner, Name: name}
		}
	}
	return diags
}

type operandRole struct {
	space    dialect.RoleSpace
	position uint32
	has      bool
}

type rowBuilder struct {
	idx       *dependencyIndex
	lookup    *dialect.Lookup
	comps     map[uint64]bool
	enums     map[uint64]bool
	events    map[uint64]bool
	partial   map[uint64]map[uint64]bool
	diags     []contract.Diagnostic
}

func (b *rowBuilder) addProperty(id, owner uint64) {
	// Native stable properties carry signed mirror identities; they
	// still need a binding name but stay out of PartialPropItems.
	if id >= 1<<63 && owner == 0 {
		if _, known := b.idx.props[id]; known {
			return
		}
	}
	p, ok := b.idx.props[id]
	if !ok || (owner != 0 && owner != p.Owner) {
		b.diags = append(b.diags, wireDiag(fmt.Sprintf("dependency: property operand %d does not bind to owner %d", id, owner)))
		return
	}
	if p.Owner >= floorID {
		b.comps[p.Owner] = true
	}
	if b.partial[p.Owner] == nil {
		b.partial[p.Owner] = map[uint64]bool{}
	}
	b.partial[p.Owner][id] = true
}

func (b *rowBuilder) applySupplement(s FactsSupplement) {
	for _, id := range s.Events {
		if _, known := b.idx.eventPaths[id]; !known {
			b.diags = append(b.diags, wireDiag(fmt.Sprintf("dependency: source event %d has no declaration", id)))
			continue
		}
		b.events[id] = true
	}
	for _, p := range s.Properties {
		if p.Owner == 0 {
			b.diags = append(b.diags, wireDiag(fmt.Sprintf("dependency: unbound owner of source property %d", p.ID)))
			continue
		}
		b.addProperty(p.ID, p.Owner)
	}
	for _, id := range s.Enums {
		if id >= floorID {
			b.enums[id] = true
		}
	}
	for _, id := range s.Components {
		if id < floorID {
			continue
		}
		_, isComp := b.idx.compPaths[id]
		_, isEnum := b.idx.enumPaths[id]
		if isComp || isEnum {
			b.comps[id] = true
		}
	}
}

func (b *rowBuilder) visit(data []byte, schema string, parent operandRole, depth int) {
	if depth > 64 {
		b.diags = append(b.diags, wireDiag("dependency: nesting too deep at "+schema))
		return
	}
	fields, err := wire.Decode(data)
	if err != nil {
		b.diags = append(b.diags, wireDiag("dependency: decode "+schema+": "+err.Error()))
		return
	}
	if schema == "Rule" {
		if id, ok := msgVarField(data, 1); ok {
			if _, known := b.idx.eventPaths[id]; known {
				b.events[id] = true
			}
		}
	}
	opName := ""
	if schema == "FuncCaller" {
		opName, _ = msgStringField(data, 2)
	}
	counts := map[uint32]uint32{}
	for _, f := range fields {
		no := uint32(f.No)
		idx := counts[no]
		counts[no]++
		spec, known := b.lookup.WireField(schema, no)
		if known && spec.Kind == "message" && spec.Sub != "" && f.Wire == wire.WireLen {
			childRole := parent
			if schema == "FuncCaller" {
				childRole = operandRole{}
				roleName := strings.TrimPrefix(opName, "Invoke ")
				if role, ok := b.lookup.RoleByName(roleName); ok && no == 4 && uint32(role.Position) == idx {
					childRole = operandRole{space: role.Space, position: uint32(role.Position), has: true}
				}
			}
			b.visit(f.Bytes, spec.Sub, childRole, depth+1)
			continue
		}
		var numbers []uint64
		switch f.Wire {
		case wire.WireVarint:
			numbers = []uint64{f.Var}
		case wire.WireLen:
			if known && spec.Kind == "packed" {
				if vals, err := decodePacked(f.Bytes); err == nil {
					numbers = vals
				}
			}
		}
		for _, id := range numbers {
			if space, ok := b.lookup.IDSpaceOf(schema, no); ok && space == dialect.IDSpaceType {
				if _, known := b.idx.compPaths[id]; known && id >= floorID {
					b.comps[id] = true
				}
			}
			if schema == "VarValue" && no == 17 && parent.has {
				switch parent.space {
				case dialect.RoleProp:
					b.addProperty(id, 0)
				case dialect.RoleEvent:
					if _, known := b.idx.eventPaths[id]; !known {
						b.diags = append(b.diags, wireDiag(fmt.Sprintf("dependency: event operand %d has no declaration", id)))
					} else {
						b.events[id] = true
					}
				}
			}
		}
	}
}

func wireDiag(msg string) contract.Diagnostic {
	return contract.Diagnostic{
		Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
		Phase: contract.PhaseEmit, Message: msg,
	}
}

func msgVarField(data []byte, no uint32) (uint64, bool) {
	fields, err := wire.Decode(data)
	if err != nil {
		return 0, false
	}
	for _, f := range fields {
		if uint32(f.No) == no && f.Wire == wire.WireVarint {
			return f.Var, true
		}
	}
	return 0, false
}

func msgStringField(data []byte, no uint32) (string, bool) {
	fields, err := wire.Decode(data)
	if err != nil {
		return "", false
	}
	for _, f := range fields {
		if uint32(f.No) == no && f.Wire == wire.WireLen {
			return string(f.Bytes), true
		}
	}
	return "", false
}

func msgPackedField(data []byte, no uint32) ([]uint64, error) {
	fields, err := wire.Decode(data)
	if err != nil {
		return nil, err
	}
	for _, f := range fields {
		if uint32(f.No) == no && f.Wire == wire.WireLen {
			return decodePacked(f.Bytes)
		}
	}
	return nil, nil
}

func decodePacked(b []byte) ([]uint64, error) {
	var out []uint64
	for len(b) > 0 {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			return nil, fmt.Errorf("bad packed varint")
		}
		out = append(out, v)
		b = b[n:]
	}
	return out, nil
}

func sortedIDSet(m map[uint64]bool) []uint64 {
	if len(m) == 0 {
		return nil
	}
	out := make([]uint64, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// DeriveDependencyRows computes final ScriptDepend rows (keyed by
// display path) for every graph and assembly in the bundle.
func DeriveDependencyRows(in DependencyInput) (map[string]DepRow, []contract.Diagnostic) {
	var diags []contract.Diagnostic
	idx := &dependencyIndex{}
	diags = append(diags, idx.build(in)...)

	rows := map[string]DepRow{}

	// Assembly rows first: sorted deduped single edges (V1), only
	// when the header imports project files.
	for display := range in.AssemblyBlobs {
		imports := in.Imports[display]
		if len(imports) == 0 {
			continue
		}
		seen := map[string]bool{}
		var scripts []string
		for _, p := range imports {
			gid := GraphIDFromPath(p, in.PrefixHex)
			if !seen[gid] {
				seen[gid] = true
				scripts = append(scripts, gid)
			}
		}
		sort.Strings(scripts)
		rows[display] = DepRow{Scripts: scripts}
	}

	for display, blobs := range in.GraphBlobs {
		b := &rowBuilder{
			idx: idx, lookup: in.Lookup,
			comps: map[uint64]bool{}, enums: map[uint64]bool{}, events: map[uint64]bool{},
			partial: map[uint64]map[uint64]bool{},
		}
		b.applySupplement(in.Supplements[display])
		for _, blob := range blobs {
			inner, err := wire.UnwrapBlob(blob, in.Lookup.ABI().GraphEnvelopeNo)
			if err != nil {
				b.diags = append(b.diags, wireDiag("dependency: graph "+display+": "+err.Error()))
				continue
			}
			b.visit(inner, "Graph", operandRole{}, 0)
		}
		diags = append(diags, b.diags...)

		row := DepRow{
			Components: sortedIDSet(b.comps),
			Enums:      sortedIDSet(b.enums),
			Events:     sortedIDSet(b.events),
		}
		if len(b.partial) > 0 {
			row.Partial = map[uint64][]uint64{}
			for owner, ids := range b.partial {
				row.Partial[owner] = sortedIDSet(ids)
			}
		}
		// Scripts: pass-major triples over imports ++ item-declaring
		// files (stock model, F-M4A-002), declaration order preserved.
		ordered := orderedUniquePaths(in.Imports[display],
			itemDeclPaths(b.comps, idx.compPaths),
			itemDeclPaths(b.enums, idx.enumPaths),
			itemDeclPaths(b.events, idx.eventPaths))
		for pass := 0; pass < 3; pass++ {
			for _, p := range ordered {
				row.Scripts = append(row.Scripts, GraphIDFromPath(p, in.PrefixHex))
			}
		}
		if len(row.Scripts) == 0 && len(row.Components) == 0 && len(row.Enums) == 0 &&
			len(row.Events) == 0 && len(row.Partial) == 0 {
			continue
		}
		rows[display] = row
	}
	return rows, diags
}

func itemDeclPaths(ids map[uint64]bool, paths map[uint64]string) []string {
	sorted := sortedIDSet(ids)
	var out []string
	for _, id := range sorted {
		if p := paths[id]; p != "" {
			out = append(out, p)
		}
	}
	return out
}

func orderedUniquePaths(groups ...[]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, g := range groups {
		for _, p := range g {
			if p == "" || seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}