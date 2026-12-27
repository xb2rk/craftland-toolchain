package dialect

import "craftland/compiler-v2.5/internal/contract"

// ScalarKind is the typed scalar/carrier vocabulary. Names map to language/ABI
// concepts; actual stock IDs come from descriptor/catalog data.
type ScalarKind uint8

const (
	ScalarUnknown ScalarKind = iota
	ScalarInt
	ScalarFloat
	ScalarBool
	ScalarString
	ScalarEntity
	ScalarNil
	ScalarObject
	ScalarList
	ScalarMap
)

func (k ScalarKind) String() string {
	switch k {
	case ScalarInt:
		return "int"
	case ScalarFloat:
		return "float"
	case ScalarBool:
		return "bool"
	case ScalarString:
		return "string"
	case ScalarEntity:
		return "entity"
	case ScalarNil:
		return "nil"
	case ScalarObject:
		return "object"
	case ScalarList:
		return "List"
	case ScalarMap:
		return "Map"
	default:
		return "unknown"
	}
}

// SchemaID identifies a wire schema.
type SchemaID string

// FieldName identifies a wire field within a schema.
type FieldName string

// OpcodeName identifies an opcode by stable name.
type OpcodeName string

// FieldHandle is a resolved typed field reference (no string lookup at emit time).
type FieldHandle struct {
	Schema SchemaID
	Field  FieldName
	Number uint32
}

func (h FieldHandle) IsZero() bool { return h.Schema == "" || h.Field == "" || h.Number == 0 }

// FieldSpec describes one wire field.
type FieldSpec struct {
	Name   FieldName
	Number uint32
}

// SchemaSpec describes one wire schema.
type SchemaSpec struct {
	Name   SchemaID
	Fields []FieldSpec
}

// OpcodeSpec describes one opcode.
type OpcodeSpec struct {
	Name OpcodeName
	Code int64
}

// ToolchainPins holds expected SHA-256 hex digests for reviewed
// toolchain artifacts (V2 desc.Pins shape). Empty means not pinned
// by this profile; the loader fails closed on any present mismatch.
type ToolchainPins struct {
	Compiler    string
	Libraries   string
	Mirror      string
	MetaTypeMap string
}

// Descriptor is immutable dialect data for one compiler generation.
type Descriptor struct {
	Name    string
	Schemas []SchemaSpec
	Opcodes []OpcodeSpec
	Pins    ToolchainPins
}

// Lookup provides typed lookups over a descriptor.
type Lookup struct {
	schemas map[SchemaID]map[FieldName]FieldHandle
	opcodes map[OpcodeName]int64
}

func NewLookup(d *Descriptor) *Lookup {
	l := &Lookup{schemas: map[SchemaID]map[FieldName]FieldHandle{}, opcodes: map[OpcodeName]int64{}}
	if d == nil {
		return l
	}
	for _, s := range d.Schemas {
		m := make(map[FieldName]FieldHandle, len(s.Fields))
		for _, f := range s.Fields {
			m[f.Name] = FieldHandle{Schema: s.Name, Field: f.Name, Number: f.Number}
		}
		l.schemas[s.Name] = m
	}
	for _, op := range d.Opcodes {
		l.opcodes[op.Name] = op.Code
	}
	return l
}

func (l *Lookup) Field(schema SchemaID, field FieldName) (FieldHandle, bool) {
	if l == nil {
		return FieldHandle{}, false
	}
	m, ok := l.schemas[schema]
	if !ok {
		return FieldHandle{}, false
	}
	h, ok := m[field]
	return h, ok
}

func (l *Lookup) Opcode(name OpcodeName) (int64, bool) {
	if l == nil {
		return 0, false
	}
	v, ok := l.opcodes[name]
	return v, ok
}

// Digest returns a deterministic digest of descriptor content.
func (d *Descriptor) Digest() contract.Digest {
	if d == nil {
		return contract.Digest{}
	}
	parts := [][]byte{
		[]byte(d.Name),
		[]byte("pin-compiler"), []byte(d.Pins.Compiler),
		[]byte("pin-libraries"), []byte(d.Pins.Libraries),
		[]byte("pin-mirror"), []byte(d.Pins.Mirror),
		[]byte("pin-meta"), []byte(d.Pins.MetaTypeMap),
	}
	for _, s := range d.Schemas {
		parts = append(parts, []byte("schema"), []byte(s.Name))
		for _, f := range s.Fields {
			parts = append(parts, []byte(f.Name), u32be(f.Number))
		}
	}
	for _, op := range d.Opcodes {
		parts = append(parts, []byte("op"), []byte(op.Name), i64be(op.Code))
	}
	return contract.SumParts(parts...)
}

func u32be(v uint32) []byte { return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)} }
func i64be(v int64) []byte {
	u := uint64(v)
	return []byte{byte(u >> 56), byte(u >> 48), byte(u >> 40), byte(u >> 32), byte(u >> 24), byte(u >> 16), byte(u >> 8), byte(u)}
}
