package wire

import (
	"encoding/binary"
	"fmt"
)

// RawField is a schema-less protobuf TLV field.
// This is used for conformance inspection of real stock outputs where the
// message schema is not (yet) fully confirmed by fact.
type RawField struct {
	Number  uint32
	Wire    uint32 // 0=varint, 1=fixed64, 2=len, 5=fixed32
	Varint  uint64
	Bytes   []byte
	Fixed32 uint32
	Fixed64 uint64
}

// DecodeRaw decodes a protobuf message without a schema.
// It fails closed on malformed/truncated input.
func DecodeRaw(data []byte) ([]RawField, error) {
	var out []RawField
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			return nil, fmt.Errorf("wire: bad tag varint")
		}
		data = data[n:]

		f := RawField{Number: uint32(tag >> 3), Wire: uint32(tag & 0x7)}
		switch f.Wire {
		case 0:
			v, n := binary.Uvarint(data)
			if n <= 0 {
				return nil, fmt.Errorf("wire: bad varint value")
			}
			f.Varint = v
			data = data[n:]
		case 1:
			if len(data) < 8 {
				return nil, fmt.Errorf("wire: truncated fixed64")
			}
			f.Fixed64 = binary.LittleEndian.Uint64(data[:8])
			f.Bytes = append([]byte{}, data[:8]...)
			data = data[8:]
		case 2:
			l, n := binary.Uvarint(data)
			if n <= 0 {
				return nil, fmt.Errorf("wire: bad length")
			}
			data = data[n:]
			if uint64(len(data)) < l {
				return nil, fmt.Errorf("wire: truncated length-delimited field")
			}
			f.Bytes = append([]byte{}, data[:int(l)]...)
			data = data[int(l):]
		case 5:
			if len(data) < 4 {
				return nil, fmt.Errorf("wire: truncated fixed32")
			}
			f.Fixed32 = binary.LittleEndian.Uint32(data[:4])
			f.Bytes = append([]byte{}, data[:4]...)
			data = data[4:]
		default:
			return nil, fmt.Errorf("wire: unsupported wire type %d", f.Wire)
		}
		out = append(out, f)
	}
	return out, nil
}
