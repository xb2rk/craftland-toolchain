// Package compwire is the compiler wire-protocol definition shared by
// the wrapper and the fake compiler: the Schemas table mirroring the
// real compiler's protobuf field layout, plus the Msg codec over it.
// This is the single most protocol-sensitive table in the codebase: if
// the compiler renumbers a field, Schemas here and the field-number
// constants in internal/compwire (historical name: internal/wrapper/message.go) must change together, and
// TestReplayCompilerSchema guards the pairing against the pinned
// compiler binary's embedded descriptors.
package compwire

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
)

// ---------- generic protobuf wire layer (order-preserving) ----------

type RawField struct {
	Num  int
	Wire int
	Var  uint64
	Data []byte // wire2 payload or wire5/wire1 fixed bytes
}

// parseVarint decodes one unsigned varint starting at i.
func parseVarint(b []byte, i int) (uint64, int) {
	var v uint64
	var shift uint
	for i < len(b) {
		c := b[i]
		i++
		v |= uint64(c&0x7f) << shift
		shift += 7
		if c&0x80 == 0 {
			break
		}
	}
	return v, i
}

// parseFields splits raw protobuf bytes into ordered RawFields, stopping at the first malformed field.
func ParseFields(data []byte) []RawField {
	var out []RawField
	i := 0
	for i < len(data) {
		tag, ni := parseVarint(data, i)
		if ni == i {
			break
		}
		i = ni
		num := int(tag >> 3)
		wire := int(tag & 7)
		switch wire {
		case 0:
			v, ni2 := parseVarint(data, i)
			i = ni2
			out = append(out, RawField{Num: num, Wire: 0, Var: v})
		case 2:
			ln, ni2 := parseVarint(data, i)
			i = ni2
			// Unsigned comparison: int(ln) overflows negative for huge
			// lengths from malformed input (fuzz-found 2026-12-12: made
			// go panic in make() below). For every length that fits the
			// remaining bytes this is exactly the old guard; only the
			// malformed-overflow case changes (return prefix fields
			// instead of panicking). This is the one deliberate
			// divergence from the v1-verbatim body.
			if ln > uint64(len(data)-i) {
				return out
			}
			payload := make([]byte, ln)
			copy(payload, data[i:i+int(ln)])
			out = append(out, RawField{Num: num, Wire: 2, Data: payload})
			i += int(ln)
		case 5:
			if i+4 > len(data) {
				return out
			}
			out = append(out, RawField{Num: num, Wire: 5, Data: append([]byte{}, data[i:i+4]...)})
			i += 4
		case 1:
			if i+8 > len(data) {
				return out
			}
			out = append(out, RawField{Num: num, Wire: 1, Data: append([]byte{}, data[i:i+8]...)})
			i += 8
		default:
			return out
		}
	}
	return out
}

// AppendVarint appends v as a varint to dst.
func AppendVarint(dst []byte, v uint64) []byte {
	var tmp [10]byte
	n := binary.PutUvarint(tmp[:], v)
	return append(dst, tmp[:n]...)
}

// encodeFields serialises RawFields back to wire bytes preserving order.
func EncodeFields(fs []RawField) []byte {
	var out []byte
	for _, f := range fs {
		out = AppendVarint(out, uint64(f.Num<<3|f.Wire))
		switch f.Wire {
		case 0:
			out = AppendVarint(out, f.Var)
		case 2:
			out = AppendVarint(out, uint64(len(f.Data)))
			out = append(out, f.Data...)
		case 5, 1:
			out = append(out, f.Data...)
		}
	}
	return out
}

// ---------- schema-guided decode/encode ----------

type FKind int

const (
	KVar FKind = iota
	KStr
	KMsg
	KPacked
	KFixed
	KOpaque
)

type FSpec struct {
	Name string
	Kind FKind
	Sub  string
}

// Schemas mirrors the real compiler's protobuf field layout per
// message type (field number -> name/kind/sub-message). This is the
// single most protocol-sensitive table in the wrapper: if the
// compiler renumbers a field or changes a kind, decode/encode and
// every gate built on them (interface sets, paired walks, the
// field-17 remap, unknown-field detection) silently follow the
// wrong layout. Fields not listed here are preserved verbatim
// in Msg.U (see Msg).
var Schemas = map[string]map[int]FSpec{
	"Graph": {
		1: {"ID", KStr, ""}, 2: {"Rules", KMsg, "Rule"}, 3: {"Variables", KMsg, "VarDef"},
		4: {"Functions", KMsg, "FuncCaller"}, 5: {"Name", KStr, ""}, 6: {"declare", KVar, ""},
	},
	"Rule": {
		1: {"EventType", KVar, ""}, 2: {"CallerData", KMsg, "FuncCaller"},
	},
	"VarDef": {
		1: {"ID", KStr, ""}, 2: {"Name", KStr, ""}, 3: {"TypeID", KVar, ""}, 4: {"Value", KMsg, "VarValue"},
	},
	"FuncCaller": {
		1: {"ID", KStr, ""}, 2: {"Name", KStr, ""}, 3: {"Type", KVar, ""}, 4: {"Params", KMsg, "VarValue"},
		5: {"SubCallerData", KMsg, "FuncCaller"}, 6: {"UseUpvalue", KVar, ""}, 7: {"ParamTypes", KPacked, ""},
		8: {"DefParamInfos", KMsg, "FuncDefParam"}, 9: {"ReturnType", KVar, ""},
	},
	"FuncDefParam": {
		1: {"IsUpvalue", KVar, ""}, 2: {"Type", KVar, ""}, 3: {"OutType", KVar, ""},
	},
	"VarValue": {
		1: {"IsList", KVar, ""}, 2: {"ListValue", KMsg, "VarValue"}, 3: {"FuncValue", KMsg, "FuncCaller"},
		4: {"BoolValue", KVar, ""}, 5: {"IntValue", KVar, ""}, 6: {"FloatValue", KFixed, ""},
		7: {"StringValue", KStr, ""}, 8: {"Vector3Value", KOpaque, ""}, 9: {"EntityRefValue", KStr, ""},
		10: {"QuaternionValue", KOpaque, ""}, 11: {"Vector2Value", KOpaque, ""}, 12: {"LocStringValue", KStr, ""},
		13: {"IsMap", KVar, ""}, 14: {"MapValue", KMsg, "MapValue"}, 15: {"IsFuncPoint", KVar, ""},
		16: {"IsInt64", KVar, ""}, 17: {"Int64Value", KVar, ""}, 18: {"BigFloatValue", KMsg, "BigFloatValue"},
	},
	"BigFloatValue": {
		1: {"Mantissa", KVar, ""}, 2: {"Exponent", KVar, ""},
	},
	"MapValue": {
		1: {"Keys", KMsg, "VarValue"}, 2: {"Values", KMsg, "VarValue"},
	},
	"Assembly": {
		1: {"CustomTypeMap", KMsg, "TypeTree"}, 2: {"CustomEnumData", KMsg, "EnumType"},
		3: {"CustomEventData", KMsg, "CustomEvent"}, 4: {"CustomAPIData", KMsg, "CustomAPI"},
		5: {"OriginalScriptPath", KStr, ""},
	},
	"TypeTree": {
		1: {"TypeMap", KMsg, "UgcType"}, 2: {"CmpProps", KMsg, "TypeProp"}, 3: {"Components", KMsg, "TypeComp"},
	},
	"UgcType": {
		1: {"Declare", KVar, ""}, 2: {"BaseTypeIDs", KPacked, ""}, 3: {"AcceptTypeIDs", KPacked, ""},
		4: {"ID", KVar, ""}, 5: {"Name", KStr, ""}, 6: {"GenericsID", KVar, ""},
		7: {"T0ID", KVar, ""}, 8: {"Attributes", KVar, ""}, 9: {"T1ID", KVar, ""},
	},
	"TypeProp": {
		1: {"ID", KVar, ""}, 2: {"Type", KVar, ""}, 3: {"DefaultValue", KMsg, "VarValue"},
		4: {"Attributes", KVar, ""}, 5: {"Name", KStr, ""},
	},
	"TypeComp": {
		1: {"ID", KVar, ""}, 2: {"Props", KPacked, ""}, 3: {"Addables", KPacked, ""}, 4: {"MutuallyExclusives", KPacked, ""},
	},
	"EnumType": {
		1: {"TypeID", KVar, ""}, 2: {"ItemTypeID", KVar, ""}, 3: {"ItemData", KMsg, "EnumItem"}, 4: {"Name", KStr, ""},
	},
	"EnumItem": {
		1: {"Name", KStr, ""}, 2: {"Value", KMsg, "VarValue"},
	},
	"CustomEvent": {
		1: {"ID", KVar, ""}, 2: {"Name", KStr, ""}, 3: {"ArgsType", KPacked, ""}, 5: {"ArgsName", KStr, ""}, 4: {"Attribute", KVar, ""},
	},
	"CustomAPI": {
		1: {"Attribute", KVar, ""}, 2: {"ID", KVar, ""}, 3: {"Name", KStr, ""},
		4: {"Args", KMsg, "CustomParam"}, 5: {"ReturnType", KVar, ""},
	},
	"CustomParam": {
		1: {"IsOut", KVar, ""}, 2: {"Type", KVar, ""}, 3: {"Name", KStr, ""},
	},
}

// Wire-schema registry by descriptor WireSchema ID. The OB56 table
// above is registered under "ob56-wire-1"; a reviewed descriptor
// selects its table at session pin time (UseWireSchema). Unknown IDs
// fail closed so a generation never silently decodes with the wrong
// field layout. The active selection is process-wide process state:
// the compiler is one-shot per process, and tests pin it explicitly.
// (R6 threads the schema through calls properly if daemons ever need
// two generations in one process.)
var wireSchemas = map[string]map[string]map[int]FSpec{}
var wireSchemasMu sync.RWMutex
var activeWireSchema atomic.Value // string

func init() {
	wireSchemas["ob56-wire-1"] = Schemas
	activeWireSchema.Store("ob56-wire-1")
}

// RegisterWireSchema registers (or replaces) the field table for one
// wire-schema ID.
func RegisterWireSchema(id string, table map[string]map[int]FSpec) {
	wireSchemasMu.Lock()
	defer wireSchemasMu.Unlock()
	wireSchemas[id] = table
}

// UseWireSchema activates a registered schema ID. Unknown IDs are an
// error: decoding with the wrong layout must never happen silently.
func UseWireSchema(id string) error {
	wireSchemasMu.RLock()
	_, ok := wireSchemas[id]
	wireSchemasMu.RUnlock()
	if !ok {
		return fmt.Errorf("compwire: unknown wire schema %q", id)
	}
	activeWireSchema.Store(id)
	return nil
}

// ActiveWireSchema returns the currently selected schema ID.
func ActiveWireSchema() string {
	if v := activeWireSchema.Load(); v != nil {
		return v.(string)
	}
	return "ob56-wire-1"
}

func activeSchemaTable() map[string]map[int]FSpec {
	wireSchemasMu.RLock()
	defer wireSchemasMu.RUnlock()
	return wireSchemas[ActiveWireSchema()]
}

func schemaTable(name string) map[int]FSpec {
	return activeSchemaTable()[name]
}

// Msg is a schema-decoded message: field number -> occurrences.
// Values: uint64 (varint), string, []byte (fixed/opaque wire2), []uint64 (packed), *Msg.
type Msg struct {
	V map[int][]any
	U []RawField // unknown fields preserved verbatim
}

// DecodeMsg decodes bytes into a Msg guided by Schemas for the named message type.
func DecodeMsg(data []byte, schema string) *Msg {
	sch := schemaTable(schema)
	m := &Msg{V: map[int][]any{}}
	for _, f := range ParseFields(data) {
		spec, known := sch[f.Num]
		if !known {
			m.U = append(m.U, f)
			continue
		}
		var v any
		switch spec.Kind {
		case KStr:
			if f.Wire == 2 {
				v = string(f.Data)
			} else {
				v = f.Var
			}
		case KPacked:
			if f.Wire == 2 {
				v = unpackVarints(f.Data)
			} else {
				v = []uint64{f.Var}
			}
		case KMsg:
			if f.Wire == 2 {
				if _, ok := activeSchemaTable()[spec.Sub]; ok {
					v = DecodeMsg(f.Data, spec.Sub)
				} else {
					cp := append([]byte{}, f.Data...)
					v = cp
				}
			} else {
				v = f.Var
			}
		case KFixed:
			v = append([]byte{}, f.Data...)
		case KOpaque:
			if f.Wire == 2 {
				v = append([]byte{}, f.Data...)
			} else if f.Wire == 0 {
				v = f.Var
			} else {
				v = append([]byte{}, f.Data...)
			}
		default: // KVar
			v = f.Var
		}
		m.V[f.Num] = append(m.V[f.Num], v)
	}
	return m
}

// unpackVarints decodes a packed repeated varint payload.
func unpackVarints(data []byte) []uint64 {
	var out []uint64
	i := 0
	for i < len(data) {
		v, ni := parseVarint(data, i)
		if ni == i {
			break
		}
		i = ni
		out = append(out, v)
	}
	return out
}

// EncodeMsg serialises a Msg using Schemas; unknown fields are re-emitted verbatim.
func EncodeMsg(m *Msg, schema string) []byte {
	sch := schemaTable(schema)
	type item struct {
		num  int
		wire int
		data []byte
	}
	var items []item
	nums := make([]int, 0, len(m.V))
	for n := range m.V {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	for _, num := range nums {
		spec := sch[num]
		for _, v := range m.V[num] {
			var rf RawField
			switch spec.Kind {
			case KStr:
				s, _ := v.(string)
				rf = RawField{Num: num, Wire: 2, Data: []byte(s)}
			case KPacked:
				list, _ := v.([]uint64)
				var packed []byte
				for _, x := range list {
					packed = AppendVarint(packed, x)
				}
				rf = RawField{Num: num, Wire: 2, Data: packed}
			case KMsg:
				if sub, ok := v.(*Msg); ok {
					rf = RawField{Num: num, Wire: 2, Data: EncodeMsg(sub, spec.Sub)}
				} else if bs, ok := v.([]byte); ok {
					rf = RawField{Num: num, Wire: 2, Data: bs}
				} else if u, ok := v.(uint64); ok {
					rf = RawField{Num: num, Wire: 0, Var: u}
				}
			case KFixed:
				bs, _ := v.([]byte)
				rf = RawField{Num: num, Wire: 5, Data: bs}
			case KOpaque:
				switch t := v.(type) {
				case []byte:
					rf = RawField{Num: num, Wire: 2, Data: t}
				case uint64:
					rf = RawField{Num: num, Wire: 0, Var: t}
				default:
					continue
				}
			default: // KVar
				u, _ := v.(uint64)
				rf = RawField{Num: num, Wire: 0, Var: u}
			}
			items = append(items, item{rf.Num, rf.Wire, EncodeFields([]RawField{rf})})
		}
	}
	for _, u := range m.U {
		items = append(items, item{u.Num, u.Wire, EncodeFields([]RawField{u})})
	}
	sort.SliceStable(items, func(a, b int) bool { return items[a].num < items[b].num })
	var buf bytes.Buffer
	for _, it := range items {
		buf.Write(it.data)
	}
	return buf.Bytes()
}

// unwrap returns field 2 (ContentData) payload of a UGCVersionControlData blob.
func UnwrapBlob(data []byte) []byte {
	for _, f := range ParseFields(data) {
		if f.Num == 2 && f.Wire == 2 {
			return f.Data
		}
	}
	return data
}

// wrapBlob wraps a graph payload in the compiled-blob envelope (inverse of unwrapBlob).
func WrapBlob(inner []byte) []byte {
	return EncodeFields([]RawField{{Num: 2, Wire: 2, Data: inner}})
}
