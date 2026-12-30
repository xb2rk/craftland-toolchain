// Package wire is the sole owner of the compiler's protobuf wire
// schema: message/field layout, the Msg codec, and the VarValue
// constructors every emitter shares. If the stock compiler
// renumbers a field, this package's schema table is the one place
// that changes — no consumer keeps its own field numbers.
//
// Semantics ported from V3 internal/wire (itself from V1 compwire);
// the shape is new: V3 keyed Msg by raw int field numbers with
// []any values, so a wrong-field access compiled fine and failed
// silently. Here fields are typed handles (Field) and values are a
// sealed Value union, so misuse is a panic at the call site or a
// compile error.
package wire

import "encoding/binary"

// RawField is one raw protobuf field in wire order. It is the
// preservation currency for unknown/mismatched fields: anything
// the schema does not claim round-trips verbatim through here.
type RawField struct {
	Num  int
	Wire int
	Var  uint64
	Data []byte // wire-2 payload, or wire-5/wire-1 fixed bytes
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

// ParseFields splits raw protobuf bytes into ordered RawFields,
// stopping at the first malformed field and returning the valid
// prefix. It never panics on malformed input (fuzz-hardened in V3:
// an overflowing length prefix must not reach make()). Payload
// slices alias data (no copies — profile: per-field payload
// copies dominated decode allocations); callers must not mutate
// the returned Data slices or retain them past the input buffer.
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
		wireType := int(tag & 7)
		switch wireType {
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
			out = append(out, RawField{Num: num, Wire: 2, Data: data[i : i+int(ln)]})
			i += int(ln)
		case 5:
			if i+4 > len(data) {
				return out
			}
			out = append(out, RawField{Num: num, Wire: 5, Data: data[i : i+4]})
			i += 4
		case 1:
			if i+8 > len(data) {
				return out
			}
			out = append(out, RawField{Num: num, Wire: 1, Data: data[i : i+8]})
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

// EncodeFields serialises RawFields back to wire bytes preserving
// order.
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
