package compwire

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"sort"
)

// Codec binds one wire-schema table to encode/decode operations.
// A Codec is immutable and safe for concurrent use; the Generation
// owns one.
type Codec struct {
	WireSchema string
	Table      Table
}

var registeredTables = map[string]Table{
	OB56WireSchemaID: OB56Table(),
}

// New returns the codec for a reviewed wire-schema ID. Unknown IDs
// fail closed: decoding with the wrong layout must never happen.
func New(wireSchema string) (*Codec, error) {
	table, ok := registeredTables[wireSchema]
	if !ok {
		return nil, fmt.Errorf("compwire: unknown wire schema %q", wireSchema)
	}
	return &Codec{WireSchema: wireSchema, Table: table}, nil
}

// Register adds (or replaces) a schema table under an ID. It exists
// for future generations and tests; production generations register
// in this package's init-time table above when reviewed.
func Register(id string, table Table) {
	registeredTables[id] = table
}

// Validate checks m against its schema: every field must be
// declared, value kinds must match the spec, sub-messages must
// name the expected schema, fixed fields must be 4 bytes.
func (c *Codec) Validate(m *Message) error {
	if m == nil {
		return fmt.Errorf("compwire: nil message")
	}
	schema, ok := c.Table[m.Schema]
	if !ok {
		return fmt.Errorf("compwire: unknown message schema %q", m.Schema)
	}
	for _, f := range m.Fields {
		spec, known := schema[f.Num]
		if !known {
			return fmt.Errorf("compwire: %s has no field %d in %s", m.Schema, f.Num, c.WireSchema)
		}
		if f.Kind != spec.Kind {
			return fmt.Errorf("compwire: %s.%s kind %s, want %s", m.Schema, spec.Name, f.Kind, spec.Kind)
		}
		switch spec.Kind {
		case KFixed:
			if len(f.Value.Bytes) != 4 {
				return fmt.Errorf("compwire: %s.%s fixed field has %d bytes, want 4", m.Schema, spec.Name, len(f.Value.Bytes))
			}
		case KMsg:
			if f.Value.Msg == nil {
				return fmt.Errorf("compwire: %s.%s has nil sub-message", m.Schema, spec.Name)
			}
			if f.Value.Msg.Schema != "" && f.Value.Msg.Schema != spec.Sub {
				return fmt.Errorf("compwire: %s.%s sub-message schema %q, want %q", m.Schema, spec.Name, f.Value.Msg.Schema, spec.Sub)
			}
			if err := c.Validate(f.Value.Msg); err != nil {
				return err
			}
		}
	}
	return nil
}

// Encode validates and serializes m. Fields are emitted in
// ascending field-number order (stable for repeats), matching
// stock's encoding; unknown fields decoded earlier are preserved
// in the same order.
func (c *Codec) Encode(m *Message) ([]byte, error) {
	if err := c.Validate(m); err != nil {
		return nil, err
	}
	return c.encode(m), nil
}

func (c *Codec) encode(m *Message) []byte {
	type item struct {
		num  int
		data []byte
	}
	schema := c.Table[m.Schema]
	items := make([]item, 0, len(m.Fields)+len(m.Unknown))
	for _, f := range m.Fields {
		spec := schema[f.Num]
		var buf []byte
		switch f.Kind {
		case KVar:
			buf = appendVarint(buf, uint64(f.Num<<3|0))
			buf = appendVarint(buf, f.Value.Var)
		case KStr:
			buf = appendVarint(buf, uint64(f.Num<<3|2))
			buf = appendVarint(buf, uint64(len(f.Value.Str)))
			buf = append(buf, f.Value.Str...)
		case KMsg:
			sub := f.Value.Msg
			if sub.Schema == "" {
				sub = &Message{Schema: spec.Sub, Fields: sub.Fields, Unknown: sub.Unknown}
			}
			payload := c.encode(sub)
			buf = appendVarint(buf, uint64(f.Num<<3|2))
			buf = appendVarint(buf, uint64(len(payload)))
			buf = append(buf, payload...)
		case KPacked:
			var packed []byte
			for _, v := range f.Value.Packed {
				packed = appendVarint(packed, v)
			}
			buf = appendVarint(buf, uint64(f.Num<<3|2))
			buf = appendVarint(buf, uint64(len(packed)))
			buf = append(buf, packed...)
		case KFixed:
			buf = appendVarint(buf, uint64(f.Num<<3|5))
			buf = append(buf, f.Value.Bytes...)
		case KOpaque:
			buf = appendVarint(buf, uint64(f.Num<<3|2))
			buf = appendVarint(buf, uint64(len(f.Value.Bytes)))
			buf = append(buf, f.Value.Bytes...)
		}
		items = append(items, item{num: f.Num, data: buf})
	}
	for _, u := range m.Unknown {
		items = append(items, item{num: u.Num, data: encodeRaw(u)})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].num < items[j].num })
	var out bytes.Buffer
	for _, it := range items {
		out.Write(it.data)
	}
	return out.Bytes()
}

func encodeRaw(u RawField) []byte {
	var buf []byte
	buf = appendVarint(buf, uint64(u.Num<<3|u.Wire))
	switch u.Wire {
	case 0:
		buf = appendVarint(buf, u.Var)
	case 2:
		buf = appendVarint(buf, uint64(len(u.Data)))
		buf = append(buf, u.Data...)
	default: // 1, 5 fixed-width: Data is the raw bytes
		buf = append(buf, u.Data...)
	}
	return buf
}

func appendVarint(dst []byte, v uint64) []byte {
	var tmp [10]byte
	n := binary.PutUvarint(tmp[:], v)
	return append(dst, tmp[:n]...)
}

// Decode parses data as a message of the named schema. Fields whose
// wire type does not match the schema kind, and fields absent from
// the schema, are preserved in Unknown verbatim.
func (c *Codec) Decode(data []byte, schema string) *Message {
	m := &Message{Schema: schema}
	spec := c.Table[schema]
	for _, rf := range parseFields(data) {
		fs, known := spec[rf.Num]
		if !known {
			m.Unknown = append(m.Unknown, rf)
			continue
		}
		switch fs.Kind {
		case KVar:
			if rf.Wire == 0 {
				m.Fields = append(m.Fields, Field{Num: rf.Num, Kind: KVar, Value: Value{Var: rf.Var}})
			} else {
				m.Unknown = append(m.Unknown, rf)
			}
		case KStr:
			if rf.Wire == 2 {
				m.Fields = append(m.Fields, Field{Num: rf.Num, Kind: KStr, Value: Value{Str: string(rf.Data)}})
			} else {
				m.Unknown = append(m.Unknown, rf)
			}
		case KMsg:
			if rf.Wire == 2 {
				if _, subKnown := c.Table[fs.Sub]; subKnown {
					m.Fields = append(m.Fields, Field{Num: rf.Num, Kind: KMsg, Value: Value{Msg: c.Decode(rf.Data, fs.Sub)}})
				} else {
					m.Unknown = append(m.Unknown, rf)
				}
			} else {
				m.Unknown = append(m.Unknown, rf)
			}
		case KPacked:
			if rf.Wire == 2 {
				m.Fields = append(m.Fields, Field{Num: rf.Num, Kind: KPacked, Value: Value{Packed: unpackVarints(rf.Data)}})
			} else if rf.Wire == 0 {
				m.Fields = append(m.Fields, Field{Num: rf.Num, Kind: KPacked, Value: Value{Packed: []uint64{rf.Var}}})
			} else {
				m.Unknown = append(m.Unknown, rf)
			}
		case KFixed:
			if rf.Wire == 5 {
				m.Fields = append(m.Fields, Field{Num: rf.Num, Kind: KFixed, Value: Value{Bytes: append([]byte(nil), rf.Data...)}})
			} else {
				m.Unknown = append(m.Unknown, rf)
			}
		case KOpaque:
			if rf.Wire == 2 {
				m.Fields = append(m.Fields, Field{Num: rf.Num, Kind: KOpaque, Value: Value{Bytes: append([]byte(nil), rf.Data...)}})
			} else {
				m.Unknown = append(m.Unknown, rf)
			}
		}
	}
	return m
}

// WrapBlob wraps a graph payload in the compiled-blob envelope:
// field 2 (ContentData) carries the inner message bytes. Stock
// graph/assembly files are blobs in this envelope.
func (c *Codec) WrapBlob(inner []byte) []byte {
	return encodeRaw(RawField{Num: 2, Wire: 2, Data: inner})
}

// UnwrapBlob returns the field-2 payload of a blob, or the input
// unchanged when no such field exists.
func (c *Codec) UnwrapBlob(data []byte) []byte {
	for _, f := range parseFields(data) {
		if f.Num == 2 && f.Wire == 2 {
			return f.Data
		}
	}
	return data
}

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

// parseFields splits raw protobuf bytes into ordered raw fields,
// stopping at the first malformed field. Oversized length prefixes
// truncate instead of panicking (fuzz-hardened).
func parseFields(data []byte) []RawField {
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

func unpackVarints(data []byte) []uint64 {
	var out []uint64
	for i := 0; i < len(data); {
		v, ni := parseVarint(data, i)
		if ni == i {
			break
		}
		out = append(out, v)
		i = ni
	}
	return out
}
