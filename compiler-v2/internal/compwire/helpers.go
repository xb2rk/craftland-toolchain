package compwire

import "math"

// Convenience constructors for building messages. These keep call sites
// readable without hardcoding wire details.

func V(v uint64) Value           { return Value{Kind: KindVarint, Var: v} }
func S(s string) Value           { return Value{Kind: KindString, Str: s} }
func B(b []byte) Value           { return Value{Kind: KindBytes, Bytes: append([]byte{}, b...)} }
func M(m *Msg) Value             { return Value{Kind: KindMessage, Msg: m} }
func P(vs []uint64) Value        { return Value{Kind: KindPackedVarint, Packed: append([]uint64{}, vs...)} }
func F32(b []byte) Value         { return Value{Kind: KindFixed32, Bytes: append([]byte{}, b...)} }

func (m *Msg) SetVar(field uint32, v uint64)   { m.Fields[field] = []Value{V(v)} }
func (m *Msg) SetStr(field uint32, s string)   { m.Fields[field] = []Value{S(s)} }
func (m *Msg) SetMsg(field uint32, sub *Msg)   { m.Fields[field] = []Value{M(sub)} }
func (m *Msg) SetPacked(field uint32, vs []uint64) { m.Fields[field] = []Value{P(vs)} }
func (m *Msg) SetBytes(field uint32, b []byte) { m.Fields[field] = []Value{B(b)} }

func (m *Msg) SetF32(field uint32, f float32) {
	var b [4]byte
	bits := math.Float32bits(f)
	b[0] = byte(bits)
	b[1] = byte(bits >> 8)
	b[2] = byte(bits >> 16)
	b[3] = byte(bits >> 24)
	m.Fields[field] = []Value{{Kind: KindFixed32, Bytes: b[:]}}
}


// First returns the first value for field and whether it exists.
func (m *Msg) First(field uint32) (Value, bool) {
	vs := m.Fields[field]
	if len(vs) == 0 { return Value{}, false }
	return vs[0], true
}
