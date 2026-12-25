// Package compwire provides a schema-driven protobuf wire codec for OB56 data.
//
// Design goals (v2): no global mutable schema, no hardcoded field numbers in
// codec logic, typed kinds/enums, fail-closed on malformed input, and unknown
// fields preserved verbatim. The schema (field numbers/kinds) is data supplied
// by a Schema implementation (see model package for stock OB56 descriptors).
//
// Provenance note: the stock OB56 message layout was originally mirrored in v1
// (compiler/internal/compwire). v2 keeps the same wire semantics but expresses
// schema as typed data and keeps codec logic schema-agnostic.
// DEBT-M4B-001: field layout borrowed from v1/oracle-verified behavior; any
// mismatch found by conformance harness must be resolved via REA+Ghidra fact.
package compwire

import (
	"encoding/binary"
	"fmt"
	"sort"
)

// WireType is the protobuf wire type. Only standard types are supported.
type WireType uint8

const (
	WireVarint  WireType = 0
	WireFixed64 WireType = 1
	WireLen     WireType = 2
	WireFixed32 WireType = 5
)

// Kind describes how a schema field is interpreted.
type Kind uint8

const (
	KindInvalid     Kind = iota
	KindVarint           // uint64 varint
	KindString           // UTF-8 string (wire len)
	KindMessage          // nested message (wire len)
	KindPackedVarint     // packed repeated varints (wire len) or single varint
	KindFixed32          // 4-byte fixed (wire 5)
	KindBytes            // opaque bytes (wire len) or varint passthrough
)

func (k Kind) String() string {
	switch k {
	case KindVarint:
		return "varint"
	case KindString:
		return "string"
	case KindMessage:
		return "message"
	case KindPackedVarint:
		return "packed-varint"
	case KindFixed32:
		return "fixed32"
	case KindBytes:
		return "bytes"
	default:
		return "invalid"
	}
}

// FieldSpec describes one field in a message schema.
type FieldSpec struct {
	Number  uint32
	Name    string
	Kind    Kind
	Message string // nested message schema name when Kind==KindMessage
}

// MessageSpec describes one message schema.
type MessageSpec struct {
	Name   string
	Fields []FieldSpec
}

// Schema resolves message specs by name. Implementations must be read-only.
type Schema interface {
	Message(name string) (MessageSpec, bool)
}

// RawField is an undecoded wire field (used for unknown-field preservation).
type RawField struct {
	Number uint32
	Wire   WireType
	Var    uint64
	Data   []byte
}

// Value is one decoded field value.
type Value struct {
	Kind    Kind
	Var     uint64
	Str     string
	Bytes   []byte
	Msg     *Msg
	Packed  []uint64
}

// Msg is a decoded message: field number -> ordered values.
// Unknown fields are preserved verbatim.
type Msg struct {
	Name    string
	Fields  map[uint32][]Value
	Unknown []RawField
	order   []uint32 // optional explicit field emission order (stock parity)
}

// SetOrder sets explicit field emission order. When empty, Encode uses numeric order.
func (m *Msg) SetOrder(nums ...uint32) { m.order = append([]uint32(nil), nums...) }

func NewMsg(name string) *Msg {
	return &Msg{Name: name, Fields: map[uint32][]Value{}}
}

func (m *Msg) AddVar(field uint32, v uint64) { m.Fields[field] = append(m.Fields[field], Value{Kind: KindVarint, Var: v}) }
func (m *Msg) AddStr(field uint32, s string) { m.Fields[field] = append(m.Fields[field], Value{Kind: KindString, Str: s}) }
func (m *Msg) AddBytes(field uint32, b []byte) {
	cp := append([]byte{}, b...)
	m.Fields[field] = append(m.Fields[field], Value{Kind: KindBytes, Bytes: cp})
}
func (m *Msg) AddMsg(field uint32, sub *Msg) { m.Fields[field] = append(m.Fields[field], Value{Kind: KindMessage, Msg: sub}) }
func (m *Msg) AddPacked(field uint32, vs []uint64) {
	cp := append([]uint64{}, vs...)
	m.Fields[field] = append(m.Fields[field], Value{Kind: KindPackedVarint, Packed: cp})
}
func (m *Msg) AddFixed32(field uint32, b []byte) {
	cp := append([]byte{}, b...)
	m.Fields[field] = append(m.Fields[field], Value{Kind: KindFixed32, Bytes: cp})
}

func (m *Msg) GetStr(field uint32) string {
	vs := m.Fields[field]
	if len(vs) == 0 { return "" }
	return vs[0].Str
}
func (m *Msg) GetVar(field uint32) (uint64, bool) {
	vs := m.Fields[field]
	if len(vs) == 0 { return 0, false }
	return vs[0].Var, true
}
func (m *Msg) GetMsg(field uint32) *Msg {
	vs := m.Fields[field]
	if len(vs) == 0 { return nil }
	return vs[0].Msg
}
func (m *Msg) GetMsgs(field uint32) []*Msg {
	vs := m.Fields[field]
	out := make([]*Msg, 0, len(vs))
	for _, v := range vs {
		if v.Msg != nil { out = append(out, v.Msg) }
	}
	return out
}
func (m *Msg) GetPacked(field uint32) []uint64 {
	vs := m.Fields[field]
	if len(vs) == 0 { return nil }
	return vs[0].Packed
}

// Decode decodes a message using schema. Unknown fields are preserved.
func Decode(data []byte, msgName string, s Schema) (*Msg, error) {
	spec, ok := s.Message(msgName)
	if !ok {
		return nil, fmt.Errorf("compwire: unknown schema %q", msgName)
	}
	index := indexSpec(spec)
	msg := NewMsg(msgName)

	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			return nil, fmt.Errorf("compwire: bad tag in %s", msgName)
		}
		data = data[n:]
		num := uint32(tag >> 3)
		wt := WireType(tag & 7)

		raw, rest, err := readRaw(num, wt, data)
		if err != nil {
			return nil, fmt.Errorf("compwire: %s field %d: %w", msgName, num, err)
		}
		data = rest

		fs, known := index[num]
		if !known {
			msg.Unknown = append(msg.Unknown, raw)
			continue
		}
		val, err := decodeValue(raw, fs, s)
		if err != nil {
			return nil, fmt.Errorf("compwire: %s.%s: %w", msgName, fs.Name, err)
		}
		msg.Fields[num] = append(msg.Fields[num], val)
	}
	return msg, nil
}

func readRaw(num uint32, wt WireType, data []byte) (RawField, []byte, error) {
	r := RawField{Number: num, Wire: wt}
	switch wt {
	case WireVarint:
		v, n := binary.Uvarint(data)
		if n <= 0 { return r, nil, fmt.Errorf("bad varint") }
		r.Var = v
		return r, data[n:], nil
	case WireFixed64:
		if len(data) < 8 { return r, nil, fmt.Errorf("truncated fixed64") }
		r.Data = append([]byte{}, data[:8]...)
		return r, data[8:], nil
	case WireLen:
		l, n := binary.Uvarint(data)
		if n <= 0 { return r, nil, fmt.Errorf("bad len") }
		data = data[n:]
		if uint64(len(data)) < l { return r, nil, fmt.Errorf("truncated len") }
		r.Data = append([]byte{}, data[:int(l)]...)
		return r, data[int(l):], nil
	case WireFixed32:
		if len(data) < 4 { return r, nil, fmt.Errorf("truncated fixed32") }
		r.Data = append([]byte{}, data[:4]...)
		return r, data[4:], nil
	default:
		return r, nil, fmt.Errorf("unsupported wire type %d", wt)
	}
}

func decodeValue(raw RawField, fs FieldSpec, s Schema) (Value, error) {
	switch fs.Kind {
	case KindVarint:
		if raw.Wire != WireVarint { return Value{}, fmt.Errorf("expected varint, got wire %d", raw.Wire) }
		return Value{Kind: KindVarint, Var: raw.Var}, nil
	case KindString:
		if raw.Wire == WireVarint {
			// Stock can encode a varint flag in a string-typed field (e.g. FuncCaller.f1).
			return Value{Kind: KindVarint, Var: raw.Var}, nil
		}
		if raw.Wire != WireLen { return Value{}, fmt.Errorf("expected len for string, got wire %d", raw.Wire) }
		return Value{Kind: KindString, Str: string(raw.Data)}, nil
	case KindBytes:
		if raw.Wire == WireLen { return Value{Kind: KindBytes, Bytes: raw.Data}, nil }
		if raw.Wire == WireVarint { return Value{Kind: KindVarint, Var: raw.Var}, nil }
		return Value{Kind: KindBytes, Bytes: raw.Data}, nil
	case KindFixed32:
		if raw.Wire != WireFixed32 { return Value{}, fmt.Errorf("expected fixed32, got wire %d", raw.Wire) }
		return Value{Kind: KindFixed32, Bytes: raw.Data}, nil
	case KindPackedVarint:
		if raw.Wire == WireLen {
			packed, err := decodePacked(raw.Data)
			if err != nil { return Value{}, err }
			return Value{Kind: KindPackedVarint, Packed: packed}, nil
		}
		if raw.Wire == WireVarint {
			return Value{Kind: KindPackedVarint, Packed: []uint64{raw.Var}}, nil
		}
		return Value{}, fmt.Errorf("expected packed varint, got wire %d", raw.Wire)
	case KindMessage:
		if raw.Wire == WireVarint { return Value{Kind: KindVarint, Var: raw.Var}, nil }
		if raw.Wire != WireLen { return Value{}, fmt.Errorf("expected len for message, got wire %d", raw.Wire) }
		if fs.Message == "" {
			return Value{Kind: KindBytes, Bytes: raw.Data}, nil
		}
		if _, ok := s.Message(fs.Message); !ok {
			return Value{Kind: KindBytes, Bytes: raw.Data}, nil
		}
		sub, err := Decode(raw.Data, fs.Message, s)
		if err != nil { return Value{}, err }
		return Value{Kind: KindMessage, Msg: sub}, nil
	default:
		return Value{}, fmt.Errorf("unknown kind %d", fs.Kind)
	}
}

func decodePacked(data []byte) ([]uint64, error) {
	var out []uint64
	for len(data) > 0 {
		v, n := binary.Uvarint(data)
		if n <= 0 { return nil, fmt.Errorf("bad packed varint") }
		out = append(out, v)
		data = data[n:]
	}
	return out, nil
}

// Encode encodes a message using schema. Unknown fields are re-emitted.
func Encode(m *Msg, s Schema) ([]byte, error) {
	if m == nil { return nil, nil }
	spec, ok := s.Message(m.Name)
	if !ok { return nil, fmt.Errorf("compwire: unknown schema %q", m.Name) }
	index := indexSpec(spec)

	nums := make([]uint32, 0, len(m.Fields))
	if len(m.order) > 0 {
		seen := map[uint32]bool{}
		for _, n := range m.order {
			if seen[n] { continue }
			if _, ok := m.Fields[n]; ok { nums = append(nums, n); seen[n] = true }
		}
		var extra []uint32
		for n := range m.Fields { if !seen[n] { extra = append(extra, n) } }
		sort.Slice(extra, func(i, j int) bool { return extra[i] < extra[j] })
		nums = append(nums, extra...)
	} else {
		for n := range m.Fields { nums = append(nums, n) }
		sort.Slice(nums, func(i, j int) bool { return nums[i] < nums[j] })
	}

	var out []byte
	for _, num := range nums {
		fs, ok := index[num]
		if !ok {
			return nil, fmt.Errorf("compwire: unknown field %d in %s", num, m.Name)
		}
		for _, v := range m.Fields[num] {
			b, err := encodeValue(num, fs, v, s)
			if err != nil { return nil, fmt.Errorf("compwire: %s.%s: %w", m.Name, fs.Name, err) }
			out = append(out, b...)
		}
	}
	for _, u := range m.Unknown {
		out = append(out, encodeRaw(u)...)
	}
	return out, nil
}

func encodeValue(num uint32, fs FieldSpec, v Value, s Schema) ([]byte, error) {
	tag := uint64(num) << 3
	// Trust explicit value kind for simple scalars (allows mixed-kind repeated
	// fields like FuncCaller.f1 which can be string span or varint flag in stock).
	if v.Kind == KindVarint && fs.Kind != KindVarint && fs.Kind != KindPackedVarint && fs.Kind != KindMessage {
		var out []byte
		out = appendUvarint(out, tag|uint64(WireVarint))
		out = appendUvarint(out, v.Var)
		return out, nil
	}
	switch fs.Kind {
	case KindVarint:
		var out []byte
		out = appendUvarint(out, tag|uint64(WireVarint))
		out = appendUvarint(out, v.Var)
		return out, nil
	case KindString:
		var out []byte
		out = appendUvarint(out, tag|uint64(WireLen))
		out = appendBytes(out, []byte(v.Str))
		return out, nil
	case KindBytes:
		if v.Kind == KindVarint {
			var out []byte
			out = appendUvarint(out, tag|uint64(WireVarint))
			out = appendUvarint(out, v.Var)
			return out, nil
		}
		var out []byte
		out = appendUvarint(out, tag|uint64(WireLen))
		out = appendBytes(out, v.Bytes)
		return out, nil
	case KindFixed32:
		var out []byte
		out = appendUvarint(out, tag|uint64(WireFixed32))
		if len(v.Bytes) != 4 { return nil, fmt.Errorf("fixed32 wants 4 bytes, got %d", len(v.Bytes)) }
		out = append(out, v.Bytes...)
		return out, nil
	case KindPackedVarint:
		var packed []byte
		for _, x := range v.Packed { packed = appendUvarint(packed, x) }
		var out []byte
		out = appendUvarint(out, tag|uint64(WireLen))
		out = appendBytes(out, packed)
		return out, nil
	case KindMessage:
		if v.Msg == nil && v.Kind == KindVarint {
			var out []byte
			out = appendUvarint(out, tag|uint64(WireVarint))
			out = appendUvarint(out, v.Var)
			return out, nil
		}
		if v.Msg == nil {
			return nil, nil
		}
		inner, err := Encode(v.Msg, s)
		if err != nil { return nil, err }
		var out []byte
		out = appendUvarint(out, tag|uint64(WireLen))
		out = appendBytes(out, inner)
		return out, nil
	default:
		return nil, fmt.Errorf("unknown kind %d", fs.Kind)
	}
}

func encodeRaw(r RawField) []byte {
	tag := uint64(r.Number)<<3 | uint64(r.Wire)
	var out []byte
	out = appendUvarint(out, tag)
	switch r.Wire {
	case WireVarint:
		out = appendUvarint(out, r.Var)
	case WireFixed64, WireFixed32:
		out = append(out, r.Data...)
	case WireLen:
		out = appendBytes(out, r.Data)
	}
	return out
}

func appendUvarint(dst []byte, v uint64) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], v)
	return append(dst, buf[:n]...)
}
func appendBytes(dst []byte, b []byte) []byte {
	dst = appendUvarint(dst, uint64(len(b)))
	return append(dst, b...)
}

func indexSpec(spec MessageSpec) map[uint32]FieldSpec {
	m := make(map[uint32]FieldSpec, len(spec.Fields))
	for _, f := range spec.Fields { m[f.Number] = f }
	return m
}

// WrapBlob wraps an inner payload in a top-level envelope field 2 (len).
// This matches the stock graph blob envelope observed in real outputs.
func WrapBlob(inner []byte) []byte {
	out := appendUvarint(nil, uint64(2<<3)|uint64(WireLen))
	out = appendBytes(out, inner)
	return out
}

// UnwrapBlob returns field 2 payload when present, else the original bytes.
func UnwrapBlob(data []byte) []byte {
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 { return data }
		data = data[n:]
		num := uint32(tag >> 3)
		wt := WireType(tag & 7)
		raw, rest, err := readRaw(num, wt, data)
		if err != nil { return data }
		data = rest
		if num == 2 && wt == WireLen {
			return raw.Data
		}
	}
	return data
}

// HasField reports whether msg has at least one value for field.
func (m *Msg) HasField(field uint32) bool { return len(m.Fields[field]) > 0 }
