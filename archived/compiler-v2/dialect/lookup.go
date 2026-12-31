package dialect

import (
	"sort"

	"craftland/compiler-v2/contract"
)

// Lookup is the immutable O(1) index over a Descriptor, built once when a
// Generation is loaded. Hot stages look up opcodes, carriers, schemas and
// roles by typed key instead of scanning descriptor slices.
type Lookup struct {
	desc           Descriptor
	opcodesByCode  map[contract.Opcode]OpcodeEntry
	opcodesByName  map[string]OpcodeEntry
	carriersByID   map[contract.CarrierID]CarrierSpec
	carriersByName map[string]CarrierSpec
	schemasByKind  map[SchemaKind]WireSchemaDef
	schemasByID    map[contract.SchemaID]WireSchemaDef
	schemasByName  map[string]WireSchemaDef
	rolesByName    map[string]RoleSpec
	wireFields     map[string]map[uint32]WireFieldSpec
	fieldNos       map[string]map[string]contract.FieldNo
	vectorABIs     map[uint64]VectorABIEntry
}

// BuildLookup validates d and returns its immutable indexed view.
func (d Descriptor) BuildLookup() (*Lookup, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	l := &Lookup{
		desc:           d,
		opcodesByCode:  make(map[contract.Opcode]OpcodeEntry, len(d.Opcodes)),
		opcodesByName:  make(map[string]OpcodeEntry, len(d.Opcodes)),
		carriersByID:   make(map[contract.CarrierID]CarrierSpec, len(d.Carriers)),
		carriersByName: make(map[string]CarrierSpec, len(d.Carriers)),
		schemasByKind:  make(map[SchemaKind]WireSchemaDef, len(d.WireSchemas)),
		schemasByID:    make(map[contract.SchemaID]WireSchemaDef, len(d.WireSchemas)),
		schemasByName:  make(map[string]WireSchemaDef, len(d.WireSchemas)),
		rolesByName:    make(map[string]RoleSpec, len(d.Roles)),
		wireFields:     make(map[string]map[uint32]WireFieldSpec),
		fieldNos:       make(map[string]map[string]contract.FieldNo),
		vectorABIs:     make(map[uint64]VectorABIEntry, len(d.VectorABIs)),
	}
	for _, f := range d.WireFields {
		if l.wireFields[f.Schema] == nil {
			l.wireFields[f.Schema] = make(map[uint32]WireFieldSpec)
			l.fieldNos[f.Schema] = make(map[string]contract.FieldNo)
		}
		l.wireFields[f.Schema][f.No] = f
		l.fieldNos[f.Schema][f.Name] = contract.FieldNo(f.No)
	}
	for _, op := range d.Opcodes {
		l.opcodesByCode[op.Code] = op
		l.opcodesByName[op.Name] = op
	}
	for _, c := range d.Carriers {
		l.carriersByID[c.ID] = c
		l.carriersByName[c.Name] = c
	}
	for _, s := range d.WireSchemas {
		l.schemasByKind[s.Kind] = s
		l.schemasByID[s.ID] = s
		l.schemasByName[s.Name] = s
	}
	for _, r := range d.Roles {
		l.rolesByName[r.Name] = r
	}
	for _, v := range d.VectorABIs {
		l.vectorABIs[v.CarrierID] = v
	}
	return l, nil
}

// SchemaByName returns the wire schema descriptor for a message name.
func (l *Lookup) SchemaByName(name string) (WireSchemaDef, bool) {
	s, ok := l.schemasByName[name]
	return s, ok
}

// SchemaByID returns the wire schema descriptor for a typed schema ID.
func (l *Lookup) SchemaByID(id contract.SchemaID) (WireSchemaDef, bool) {
	s, ok := l.schemasByID[id]
	return s, ok
}

// FieldNo returns a pinned wire field number by message and field name (O(1)).
func (l *Lookup) FieldNo(schema, name string) (contract.FieldNo, bool) {
	no, ok := l.fieldNos[schema][name]
	return no, ok
}

// WireField returns a pinned wire field descriptor by message name and number.
func (l *Lookup) WireField(schema string, no uint32) (WireFieldSpec, bool) {
	f, ok := l.wireFields[schema][no]
	return f, ok
}

// WireFields returns all pinned fields of a message schema in numeric order.
func (l *Lookup) WireFields(schema string) []WireFieldSpec {
	m := l.wireFields[schema]
	out := make([]WireFieldSpec, 0, len(m))
	for _, f := range m {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].No < out[j].No })
	return out
}

// ABI returns the pinned non-opcode, non-mirror ABI constants.
func (l *Lookup) ABI() ABIPins { return l.desc.ABI }

// VectorABI returns the intrinsic operator table for one pinned mirror
// carrier ID (e.g. 6 = Vector3, 159 = Vector2).
func (l *Lookup) VectorABI(carrierID uint64) (VectorABIEntry, bool) {
	e, ok := l.vectorABIs[carrierID]
	return e, ok
}

// Descriptor returns the underlying pinned descriptor.
func (l *Lookup) Descriptor() Descriptor { return l.desc }

// OpcodeByCode returns the opcode entry or false if unpinned.
func (l *Lookup) OpcodeByCode(code contract.Opcode) (OpcodeEntry, bool) {
	e, ok := l.opcodesByCode[code]
	return e, ok
}

// OpcodeByName returns the opcode entry or false if unpinned.
// Indirect intrinsic names (Connect, Math.fcc APIs) are legitimately
// unpinned here; descriptor drift on Op-prefixed names is caught by
// emit's fail-closed checks and TestDescriptorInventory.
func (l *Lookup) OpcodeByName(name OpcodeName) (OpcodeEntry, bool) {
	e, ok := l.opcodesByName[string(name)]
	return e, ok
}

// CarrierByID returns the carrier pin or false if unpinned.
func (l *Lookup) CarrierByID(id contract.CarrierID) (CarrierSpec, bool) {
	c, ok := l.carriersByID[id]
	return c, ok
}

// CarrierByName returns the carrier pin or false if unpinned.
func (l *Lookup) CarrierByName(name string) (CarrierSpec, bool) {
	c, ok := l.carriersByName[name]
	return c, ok
}

// SchemaByKind returns the pinned wire schema for one message family.
func (l *Lookup) SchemaByKind(kind SchemaKind) (WireSchemaDef, bool) {
	s, ok := l.schemasByKind[kind]
	return s, ok
}

// RoleByName returns the operand role pin or false if unpinned.
func (l *Lookup) RoleByName(name string) (RoleSpec, bool) {
	r, ok := l.rolesByName[name]
	return r, ok
}
