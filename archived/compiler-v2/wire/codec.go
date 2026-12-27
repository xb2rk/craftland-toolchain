package wire

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
)

const (
	WireVarint  uint8 = 0
	WireFixed64 uint8 = 1
	WireLen     uint8 = 2
	WireFixed32 uint8 = 5
)

// Encode serialises a typed WireMessage in canonical numeric field order.
// Schema field kinds come from the pinned dialect.Lookup; unknown fields are
// only allowed as raw BytesVal passthrough (opaque, never guessed).
func Encode(msg contract.WireMessage, lookup *dialect.Lookup) ([]byte, error) {
	if lookup == nil {
		return nil, fmt.Errorf("wire: nil dialect lookup")
	}
	schema, ok := lookup.SchemaByID(msg.Schema)
	if !ok {
		return nil, fmt.Errorf("wire: unknown schema id %d", msg.Schema)
	}
	fields := make([]contract.Field, 0, len(msg.Fields))
	for _, want := range msg.Order {
		for _, f := range msg.Fields {
			if f.No == want {
				fields = append(fields, f)
			}
		}
	}
	ordered := map[contract.FieldNo]bool{}
	for _, no := range msg.Order {
		ordered[no] = true
	}
	rest := make([]contract.Field, 0, len(msg.Fields))
	for _, f := range msg.Fields {
		if !ordered[f.No] {
			rest = append(rest, f)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool { return rest[i].No < rest[j].No })
	fields = append(fields, rest...)
	var out []byte
	for _, f := range fields {
		// Field number 0 is the residue of a failed descriptor lookup;
		// encoding it would silently corrupt the message (tag 0).
		if f.No == 0 {
			return nil, fmt.Errorf("wire: %s field number 0 is invalid", schema.Name)
		}
		spec, known := lookup.WireField(schema.Name, uint32(f.No))
		tag := uint64(f.No) << 3
		switch v := f.Value.(type) {
		case contract.IntVal:
			out = appendUvarint(out, tag|uint64(WireVarint))
			out = appendUvarint(out, uint64(v))
		case contract.BoolVal:
			out = appendUvarint(out, tag|uint64(WireVarint))
			if v {
				out = appendUvarint(out, 1)
			} else {
				out = appendUvarint(out, 0)
			}
		case contract.StrVal:
			if known && spec.Kind != "string" && spec.Kind != "message" {
				return nil, fmt.Errorf("wire: %s.%d expects %s, got string", schema.Name, f.No, spec.Kind)
			}
			out = appendUvarint(out, tag|uint64(WireLen))
			out = appendBytes(out, []byte(v))
		case contract.FloatVal:
			if known && spec.Kind != "fixed32" {
				return nil, fmt.Errorf("wire: %s.%d expects %s, got fixed32", schema.Name, f.No, spec.Kind)
			}
			var b [4]byte
			binary.LittleEndian.PutUint32(b[:], math.Float32bits(float32(v)))
			out = appendUvarint(out, tag|uint64(WireFixed32))
			out = append(out, b[:]...)
		case contract.BytesVal:
			if known && spec.Kind == "message" || (known && spec.Kind == "packed") {
				out = appendUvarint(out, tag|uint64(WireLen))
				out = appendBytes(out, v)
			} else {
				// Opaque passthrough for unknown fields only.
				if known {
					return nil, fmt.Errorf("wire: %s.%d cannot accept raw bytes for %s", schema.Name, f.No, spec.Kind)
				}
				out = appendUvarint(out, tag|uint64(WireLen))
				out = appendBytes(out, v)
			}
		case contract.MsgVal:
			inner, err := Encode(contract.WireMessage(v), lookup)
			if err != nil {
				return nil, err
			}
			if len(inner) == 0 {
				continue
			}
			out = appendUvarint(out, tag|uint64(WireLen))
			out = appendBytes(out, inner)
		case contract.ListVal:
			if known && spec.Kind == "packed" {
				// Packed repeated numeric (V1 KPacked): one LEN field with
				// concatenated varints; empty lists are omitted.
				var payload []byte
				for _, item := range v {
					iv, ok := item.(contract.IntVal)
					if !ok {
						return nil, fmt.Errorf("wire: packed field %s.%d requires IntVal items, got %T", schema.Name, f.No, item)
					}
					payload = appendUvarint(payload, uint64(int64(iv)))
				}
				if len(payload) > 0 {
					out = appendUvarint(out, tag|uint64(WireLen))
					out = appendBytes(out, payload)
				}
				continue
			}
			for _, item := range v {
				b, err := Encode(contract.WireMessage{Schema: msg.Schema, Fields: []contract.Field{{No: f.No, Value: item}}}, lookup)
				if err != nil {
					return nil, err
				}
				out = append(out, b...)
			}
		default:
			return nil, fmt.Errorf("wire: unsupported field value at %s.%d", schema.Name, f.No)
		}
	}
	return out, nil
}

// RawField is one decoded protobuf TLV field with its wire kind preserved.
type RawField struct {
	No    contract.FieldNo
	Wire  uint8
	Var   uint64
	Bytes []byte
}

// Decode parses protobuf TLV bytes without guessing message schemas; it fails
// closed on malformed varints, truncation and unsupported wire types (3/4/6).
func Decode(data []byte) ([]RawField, error) {
	var out []RawField
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			return nil, fmt.Errorf("wire: bad tag varint")
		}
		data = data[n:]
		f := RawField{No: contract.FieldNo(tag >> 3), Wire: uint8(tag & 7)}
		if f.No == 0 {
			return nil, fmt.Errorf("wire: field number 0 is invalid")
		}
		switch f.Wire {
		case WireVarint:
			v, m := binary.Uvarint(data)
			if m <= 0 {
				return nil, fmt.Errorf("wire: bad varint at field %d", f.No)
			}
			f.Var, data = v, data[m:]
		case WireFixed64:
			if len(data) < 8 {
				return nil, fmt.Errorf("wire: truncated fixed64 at field %d", f.No)
			}
			f.Bytes, data = append([]byte(nil), data[:8]...), data[8:]
		case WireLen:
			l, m := binary.Uvarint(data)
			if m <= 0 {
				return nil, fmt.Errorf("wire: bad length at field %d", f.No)
			}
			data = data[m:]
			if uint64(len(data)) < l {
				return nil, fmt.Errorf("wire: truncated len-delimited field %d", f.No)
			}
			f.Bytes, data = append([]byte(nil), data[:int(l)]...), data[int(l):]
		case WireFixed32:
			if len(data) < 4 {
				return nil, fmt.Errorf("wire: truncated fixed32 at field %d", f.No)
			}
			f.Bytes, data = append([]byte(nil), data[:4]...), data[4:]
		default:
			return nil, fmt.Errorf("wire: unsupported wire type %d at field %d", f.Wire, f.No)
		}
		out = append(out, f)
	}
	return out, nil
}

// WrapBlob wraps an inner message in the pinned top-level envelope field.
func WrapBlob(inner []byte, envNo uint32) []byte {
	out := appendUvarint(nil, uint64(envNo)<<3|uint64(WireLen))
	return appendBytes(out, inner)
}

// UnwrapBlob returns the payload of the pinned envelope field, or an error.
func UnwrapBlob(data []byte, envNo uint32) ([]byte, error) {
	top, err := Decode(data)
	if err != nil {
		return nil, err
	}
	if len(top) != 1 || top[0].No != contract.FieldNo(envNo) || top[0].Wire != WireLen {
		return nil, fmt.Errorf("wire: expected single top-level envelope field %d", envNo)
	}
	return top[0].Bytes, nil
}

func appendUvarint(dst []byte, v uint64) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], v)
	return append(dst, buf[:n]...)
}

func appendBytes(dst, b []byte) []byte {
	dst = appendUvarint(dst, uint64(len(b)))
	return append(dst, b...)
}
