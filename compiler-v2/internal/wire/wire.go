package wire

import (
	"encoding/binary"
	"fmt"

	"craftland/compiler-v2/internal/model"
)

// Wire encoding (model-driven, deterministic).
//
// Why this exists: the backend must turn typed IR into bytes using schema
// descriptors (field numbers/kinds), not hardcoded magic numbers. We use a
// small protobuf-like tag/varint/length-delimited encoding because it maps
// cleanly to FieldDesc (number + kind + cardinality) and is easy to validate.
//
// This is the synthetic M2 encoding mechanism. When real OB56 facts land (M4),
// the schema numbers/descriptors change as data; the encoder/validator shape
// stays the same.

// FieldValue is one typed encoded field. No map[string]any.
type FieldValue struct {
	Number uint32
	Kind   model.FieldKind

	U32  uint32
	S32  int32
	Bool bool
	Str  string
	Raw  []byte
	Msg  *Message

	Repeated []FieldValue
}

// Message is an ordered list of typed fields.
// Order is preserved as given by the emitter so encoding is deterministic when
// the emitter is deterministic.
type Message struct {
	Name   string
	Fields []FieldValue
}

// EncodeMessage encodes a message using the schema to validate/drive field kinds.
// Unknown schema or unknown field => error (fail closed).
func EncodeMessage(msg *Message, reg model.SchemaRegistry) ([]byte, error) {
	if msg == nil {
		return nil, nil
	}
	desc, ok := reg.Message(msg.Name)
	if !ok {
		return nil, fmt.Errorf("ob56: unknown message schema %q", msg.Name)
	}
	index := indexFields(desc)
	var out []byte
	for _, f := range msg.Fields {
		fd, ok := index[f.Number]
		if !ok {
			return nil, fmt.Errorf("ob56: unknown field %d in %s", f.Number, msg.Name)
		}
		if fd.Kind != f.Kind {
			return nil, fmt.Errorf("ob56: field %s.%s kind mismatch: got %v want %v", msg.Name, fd.Name, f.Kind, fd.Kind)
		}
		var err error
		out, err = appendField(out, f, fd, reg)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func appendField(dst []byte, f FieldValue, fd model.FieldDesc, reg model.SchemaRegistry) ([]byte, error) {
	if fd.Cardinality == model.CardinalityRepeated {
		for _, item := range f.Repeated {
			item.Number = f.Number
			item.Kind = f.Kind
			var err error
			dst, err = appendSingle(dst, item, fd, reg)
			if err != nil {
				return nil, err
			}
		}
		return dst, nil
	}
	return appendSingle(dst, f, fd, reg)
}

func appendSingle(dst []byte, f FieldValue, fd model.FieldDesc, reg model.SchemaRegistry) ([]byte, error) {
	tag := f.Number << 3
	switch f.Kind {
	case model.FieldKindU32:
		dst = appendUvarint(dst, uint64(tag)|wireVarint)
		dst = appendUvarint(dst, uint64(f.U32))
	case model.FieldKindS32:
		dst = appendUvarint(dst, uint64(tag)|wireVarint)
		dst = appendUvarint(dst, uint64(uint32(f.S32)))
	case model.FieldKindBool:
		dst = appendUvarint(dst, uint64(tag)|wireVarint)
		v := uint64(0)
		if f.Bool {
			v = 1
		}
		dst = appendUvarint(dst, v)
	case model.FieldKindString:
		dst = appendUvarint(dst, uint64(tag)|wireLen)
		dst = appendBytes(dst, []byte(f.Str))
	case model.FieldKindBytes:
		dst = appendUvarint(dst, uint64(tag)|wireLen)
		dst = appendBytes(dst, f.Raw)
	case model.FieldKindMessage:
		if f.Msg == nil {
			// nil message: encode nothing (field absent) - explicit and deterministic.
			return dst, nil
		}
		inner, err := EncodeMessage(f.Msg, reg)
		if err != nil {
			return nil, err
		}
		dst = appendUvarint(dst, uint64(tag)|wireLen)
		dst = appendBytes(dst, inner)
	default:
		return nil, fmt.Errorf("ob56: unsupported field kind %v", f.Kind)
	}
	return dst, nil
}

const (
	wireVarint = 0
	wireLen    = 2
)

func appendUvarint(dst []byte, v uint64) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], v)
	return append(dst, buf[:n]...)
}

func appendBytes(dst []byte, b []byte) []byte {
	dst = appendUvarint(dst, uint64(len(b)))
	return append(dst, b...)
}

func indexFields(desc model.MessageDesc) map[uint32]model.FieldDesc {
	m := make(map[uint32]model.FieldDesc, len(desc.Fields))
	for _, f := range desc.Fields {
		m[f.Number] = f
	}
	return m
}

// DecodeMessage decodes bytes according to a schema.
// It fails closed on unknown wire types, truncated data, or unknown fields.
func DecodeMessage(data []byte, schemaName string, reg model.SchemaRegistry) (*Message, error) {
	desc, ok := reg.Message(schemaName)
	if !ok {
		return nil, fmt.Errorf("ob56: unknown message schema %q", schemaName)
	}
	index := indexFields(desc)
	msg := &Message{Name: schemaName}

	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			return nil, fmt.Errorf("ob56: bad tag varint in %s", schemaName)
		}
		data = data[n:]

		fieldNum := uint32(tag >> 3)
		wireType := uint32(tag & 0x7)
		fd, ok := index[fieldNum]
		if !ok {
			return nil, fmt.Errorf("ob56: unknown field number %d in %s", fieldNum, schemaName)
		}

		fv := FieldValue{Number: fieldNum, Kind: fd.Kind}
		var err error
		switch wireType {
		case wireVarint:
			var v uint64
			v, data, err = readUvarint(data, schemaName)
			if err != nil {
				return nil, err
			}
			switch fd.Kind {
			case model.FieldKindU32:
				fv.U32 = uint32(v)
			case model.FieldKindS32:
				fv.S32 = int32(uint32(v))
			case model.FieldKindBool:
				fv.Bool = v != 0
			default:
				return nil, fmt.Errorf("ob56: wire varint not valid for %s.%s", schemaName, fd.Name)
			}
		case wireLen:
			var b []byte
			b, data, err = readLenBytes(data, schemaName)
			if err != nil {
				return nil, err
			}
			switch fd.Kind {
			case model.FieldKindString:
				fv.Str = string(b)
			case model.FieldKindBytes:
				fv.Raw = b
			case model.FieldKindMessage:
				nested, derr := DecodeMessage(b, fd.MessageSchema, reg)
				if derr != nil {
					return nil, derr
				}
				fv.Msg = nested
			default:
				return nil, fmt.Errorf("ob56: wire len not valid for %s.%s", schemaName, fd.Name)
			}
		default:
			return nil, fmt.Errorf("ob56: unsupported wire type %d in %s", wireType, schemaName)
		}

		if fd.Cardinality == model.CardinalityRepeated {
			// Merge repeated into a single FieldValue entry for this number.
			merged := false
			for i := range msg.Fields {
				if msg.Fields[i].Number == fieldNum {
					msg.Fields[i].Repeated = append(msg.Fields[i].Repeated, fv)
					merged = true
					break
				}
			}
			if !merged {
				msg.Fields = append(msg.Fields, FieldValue{Number: fieldNum, Kind: fd.Kind, Repeated: []FieldValue{fv}})
			}
			continue
		}

		msg.Fields = append(msg.Fields, fv)
	}

	return msg, nil
}

func readUvarint(data []byte, ctx string) (uint64, []byte, error) {
	v, n := binary.Uvarint(data)
	if n <= 0 {
		return 0, nil, fmt.Errorf("ob56: bad varint in %s", ctx)
	}
	return v, data[n:], nil
}

func readLenBytes(data []byte, ctx string) ([]byte, []byte, error) {
	l, n := binary.Uvarint(data)
	if n <= 0 {
		return nil, nil, fmt.Errorf("ob56: bad length in %s", ctx)
	}
	data = data[n:]
	if uint64(len(data)) < l {
		return nil, nil, fmt.Errorf("ob56: truncated length-delimited field in %s", ctx)
	}
	b := make([]byte, int(l))
	copy(b, data[:int(l)])
	return b, data[int(l):], nil
}
