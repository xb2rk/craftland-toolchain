package dialect

import "craftland/compiler-v2/contract"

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
	rolesByName    map[string]RoleSpec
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
		rolesByName:    make(map[string]RoleSpec, len(d.Roles)),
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
	}
	for _, r := range d.Roles {
		l.rolesByName[r.Name] = r
	}
	return l, nil
}

// Descriptor returns the underlying pinned descriptor.
func (l *Lookup) Descriptor() Descriptor { return l.desc }

// OpcodeByCode returns the opcode entry or false if unpinned.
func (l *Lookup) OpcodeByCode(code contract.Opcode) (OpcodeEntry, bool) {
	e, ok := l.opcodesByCode[code]
	return e, ok
}

// OpcodeByName returns the opcode entry or false if unpinned.
func (l *Lookup) OpcodeByName(name string) (OpcodeEntry, bool) {
	e, ok := l.opcodesByName[name]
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
