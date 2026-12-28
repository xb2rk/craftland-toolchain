package dialect

import (
	"fmt"

	"craftland/compiler-v2.5/internal/contract"
)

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

// BuiltinType is the typed vocabulary of builtin/reserved type
// names (GRAMMAR §2.4/§9.1). This table is the single source for
// name -> scalar-kind and name -> pinned wire ID mappings:
// toolchain mirror validation and sema wire-ID lookups both read
// it, so the two can never drift apart. Pins are the OB56 values
// validated against BuiltinSymbol.json on load (V1 scalar pins,
// V2 builtin scalarPins); runtime IDs always come from the
// mirror itself, never from this table alone.
type BuiltinType uint8

const (
	BuiltinUnknown BuiltinType = iota
	BuiltinObject
	BuiltinBool
	BuiltinInt
	BuiltinInt64
	BuiltinFloat
	BuiltinString
	BuiltinColor
	BuiltinTypeType
	BuiltinLocString
	BuiltinBigFloat
	BuiltinNumber
	BuiltinVector2
	BuiltinVector3
	BuiltinQuaternion
	BuiltinEntity
	BuiltinList
	BuiltinMap
	BuiltinEventID
	BuiltinPropID
	BuiltinProperty
	BuiltinScriptID
	BuiltinStaticScriptID
	BuiltinComponent
)

type builtinInfo struct {
	name     string
	scalar   ScalarKind
	pin      int64
	hasPin   bool
	required bool
}

// builtinInfos is indexed by BuiltinType; order must match the
// const block above.
var builtinInfos = []builtinInfo{
	BuiltinUnknown:        {"", ScalarUnknown, 0, false, false},
	BuiltinObject:         {"object", ScalarObject, 0, true, true},
	BuiltinBool:           {"bool", ScalarBool, 2, true, true},
	BuiltinInt:            {"int", ScalarInt, 3, true, true},
	BuiltinInt64:          {"int64", ScalarInt, 108, true, false},
	BuiltinFloat:          {"float", ScalarFloat, 4, true, true},
	BuiltinString:         {"string", ScalarString, 5, true, true},
	BuiltinColor:          {"Color", ScalarUnknown, 87, true, false},
	BuiltinTypeType:       {"Type", ScalarUnknown, 1027, true, false},
	BuiltinLocString:      {"LocString", ScalarString, 0, false, false},
	BuiltinBigFloat:       {"BigFloat", ScalarFloat, 69, true, false},
	BuiltinNumber:         {"Number", ScalarUnknown, 0, false, false},
	BuiltinVector2:        {"Vector2", ScalarUnknown, 159, true, false},
	BuiltinVector3:        {"Vector3", ScalarUnknown, 6, true, false},
	BuiltinQuaternion:     {"Quaternion", ScalarUnknown, 0, false, false},
	BuiltinEntity:         {"entity", ScalarEntity, 240, true, false},
	BuiltinList:           {"List", ScalarList, 19, true, false},
	BuiltinMap:            {"Map", ScalarMap, 217, true, false},
	BuiltinEventID:        {"EventID", ScalarUnknown, 358, true, false},
	BuiltinPropID:         {"PropID", ScalarUnknown, 0, false, false},
	BuiltinProperty:       {"Property", ScalarUnknown, 180, true, false},
	BuiltinScriptID:       {"ScriptID", ScalarUnknown, 286, true, false},
	BuiltinStaticScriptID: {"StaticScriptID", ScalarUnknown, 287, true, false},
	BuiltinComponent:      {"Component", ScalarUnknown, 164, true, false},
}

func (b BuiltinType) info() builtinInfo {
	if int(b) < len(builtinInfos) {
		return builtinInfos[b]
	}
	return builtinInfo{}
}

// Name returns the canonical spelling of the builtin type.
func (b BuiltinType) Name() string { return b.info().name }

// ScalarKind returns the dialect scalar category for storage.
func (b BuiltinType) ScalarKind() ScalarKind { return b.info().scalar }

// WirePin returns the pinned OB56 wire ID, if this profile pins one.
func (b BuiltinType) WirePin() (int64, bool) {
	i := b.info()
	return i.pin, i.hasPin
}

// Required reports whether a conforming mirror must declare this
// builtin (used by toolchain scalar validation).
func (b BuiltinType) Required() bool { return b.info().required }

// AllBuiltins returns every builtin type in declaration order.
func AllBuiltins() []BuiltinType {
	out := make([]BuiltinType, 0, len(builtinInfos)-1)
	for b := BuiltinUnknown + 1; int(b) < len(builtinInfos); b++ {
		out = append(out, b)
	}
	return out
}

var builtinByName = func() map[string]BuiltinType {
	m := map[string]BuiltinType{}
	for _, b := range AllBuiltins() {
		m[b.Name()] = b
	}
	return m
}()

// BuiltinByName resolves a canonical builtin spelling to its type.
func BuiltinByName(name string) (BuiltinType, bool) {
	b, ok := builtinByName[name]
	return b, ok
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

// Features are the OB56 emitter-contract flags (V1 dialect profile
// `Features`): tuple assembly emission, platform enforcement, and
// indexed-compound-update lowering.
type Features struct {
	TupleAssembly   bool
	EnforcePlatform bool
	IndexedUpdate   bool
}

// OB56Features returns the pinned OB56 1.14 emitter contract
// (all three features enabled in the pinned profile).
func OB56Features() Features {
	return Features{TupleAssembly: true, EnforcePlatform: true, IndexedUpdate: true}
}

// OB56Floor is the pinned allocator floor for OB56 profiles: derived
// IDs start above max(editor UIDSeed, Floor).
const OB56Floor = 100000

// Descriptor is immutable dialect data for one compiler generation.
type Descriptor struct {
	Name     string
	Schemas  []SchemaSpec
	Opcodes  []OpcodeSpec
	Pins     ToolchainPins
	Floor    uint64
	Features Features
}

// Validate checks structural integrity of the descriptor: no
// empty or duplicate schema/opcode names, and no duplicate field
// names or numbers within a schema. It performs no IO and does
// not consult stock data; pin verification lives in toolchain.
func (d *Descriptor) Validate() error {
	if d == nil {
		return fmt.Errorf("dialect: nil descriptor")
	}
	schemas := map[SchemaID]bool{}
	for _, s := range d.Schemas {
		if s.Name == "" {
			return fmt.Errorf("dialect: schema with empty name")
		}
		if schemas[s.Name] {
			return fmt.Errorf("dialect: duplicate schema %q", s.Name)
		}
		schemas[s.Name] = true
		fields := map[FieldName]bool{}
		numbers := map[uint32]bool{}
		for _, f := range s.Fields {
			if f.Name == "" {
				return fmt.Errorf("dialect: schema %q has field with empty name", s.Name)
			}
			if fields[f.Name] {
				return fmt.Errorf("dialect: schema %q duplicate field %q", s.Name, f.Name)
			}
			fields[f.Name] = true
			if numbers[f.Number] {
				return fmt.Errorf("dialect: schema %q duplicate field number %d", s.Name, f.Number)
			}
			numbers[f.Number] = true
		}
	}
	opcodes := map[OpcodeName]bool{}
	for _, op := range d.Opcodes {
		if op.Name == "" {
			return fmt.Errorf("dialect: opcode with empty name")
		}
		if opcodes[op.Name] {
			return fmt.Errorf("dialect: duplicate opcode %q", op.Name)
		}
		opcodes[op.Name] = true
	}
	return nil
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
		[]byte("floor"), i64be(int64(d.Floor)),
		[]byte("features"),
		featureByte(d.Features.TupleAssembly),
		featureByte(d.Features.EnforcePlatform),
		featureByte(d.Features.IndexedUpdate),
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

func featureByte(b bool) []byte {
	if b {
		return []byte{1}
	}
	return []byte{0}
}

func u32be(v uint32) []byte { return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)} }
func i64be(v int64) []byte {
	u := uint64(v)
	return []byte{byte(u >> 56), byte(u >> 48), byte(u >> 40), byte(u >> 32), byte(u >> 24), byte(u >> 16), byte(u >> 8), byte(u)}
}
