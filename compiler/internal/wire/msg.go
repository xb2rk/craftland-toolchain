package wire

import (
	"cmp"
	"fmt"
	"slices"
)

// Value is one decoded field occurrence. The set of concrete
// types is sealed to this package; which type is legal for a
// field is decided by the schema (see Set for the compatibility
// table). (An untyped []any value would let a wrong-typed
// value compile silently and vanish at encode time.)
type Value interface{ isValue() }

// VarintValue is a wire-0 varint value (also bool/enum/ID shaped
// varints — the schema field decides the interpretation).
type VarintValue uint64

// StringValue is a wire-2 UTF-8 string value.
type StringValue string

// BytesValue is a wire-2 opaque payload or a wire-5 fixed payload
// (schema kind decides which; fixed values must be 4 bytes).
type BytesValue []byte

// PackedValue is a packed repeated varint occurrence.
type PackedValue []uint64

// MessageValue wraps a decoded sub-message.
type MessageValue struct{ Msg *Msg }

func (VarintValue) isValue()  {}
func (StringValue) isValue()  {}
func (BytesValue) isValue()   {}
func (PackedValue) isValue()  {}
func (MessageValue) isValue() {}

// fieldValues groups all occurrences of one field.
type fieldValues struct {
	field Field
	vals  []Value
}

// Msg is a schema-decoded message: typed field -> occurrences in
// wire order, plus U holding every field the schema did not claim
// (unknown numbers and wire-type mismatches), preserved verbatim
// so re-encoding is byte-stable. Kind is the message's own kind;
// DecodeMsg sets it from the requested kind.
//
// Storage is a slice sorted by field number (not a map):
// messages carry few distinct fields, and decode builds
// millions of transient sub-messages — per-message map buckets
// dominated allocation volume in profiles (2027-01-01 audit:
// DecodeMsg flat alloc was the #1 sink in validate). Set/Add/
// ensureSlot keep the slice sorted; encode relies on it (with
// a sortedness fallback for hand-assembled messages).
type Msg struct {
	Kind MessageKind
	V    []fieldValues
	U    []RawField
}

// NewMsg returns an empty message of the given kind, ready for
// Set/Add (storage grows lazily by append).
func NewMsg(kind MessageKind) *Msg {
	return &Msg{Kind: kind}
}

// slotIndex returns the index of f's entry in m.V, or -1.
func (m *Msg) slotIndex(f Field) int {
	lo, hi := 0, len(m.V)
	for lo < hi {
		mid := (lo + hi) / 2
		if m.V[mid].field.num < f.num {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	for i := lo; i < len(m.V) && m.V[i].field.num == f.num; i++ {
		if m.V[i].field == f {
			return i
		}
	}
	return -1
}

// ensureSlot returns f's entry, inserting it in field-number
// order when absent.
func (m *Msg) ensureSlot(f Field) *fieldValues {
	if i := m.slotIndex(f); i >= 0 {
		return &m.V[i]
	}
	pos := len(m.V)
	for pos > 0 && m.V[pos-1].field.num > f.num {
		pos--
	}
	m.V = append(m.V, fieldValues{})
	copy(m.V[pos+1:], m.V[pos:])
	m.V[pos] = fieldValues{field: f}
	return &m.V[pos]
}

// values returns f's occurrences without copying (nil if absent).
func (m *Msg) values(f Field) []Value {
	if i := m.slotIndex(f); i >= 0 {
		return m.V[i].vals
	}
	return nil
}

// Fields returns the distinct fields present on the
// message, in stored (field-number) order.
func (m *Msg) Fields() []Field {
	if m == nil {
		return nil
	}
	out := make([]Field, len(m.V))
	for i, e := range m.V {
		out[i] = e.field
	}
	return out
}

// WalkValues calls fn for every occurrence in stored
// order without copying (parity/witness traversals).
func (m *Msg) WalkValues(fn func(Value)) {
	if m == nil {
		return
	}
	for _, e := range m.V {
		for _, v := range e.vals {
			fn(v)
		}
	}
}

// Has reports whether f has any occurrences.
func (m *Msg) Has(f Field) bool {
	if m == nil {
		return false
	}
	m.checkField(f)
	return m.slotIndex(f) >= 0
}

// Delete removes all occurrences of f.
func (m *Msg) Delete(f Field) {
	if m == nil {
		return
	}
	m.checkField(f)
	if i := m.slotIndex(f); i >= 0 {
		m.V = append(m.V[:i], m.V[i+1:]...)
	}
}

// Encode serialises the message (see EncodeMsg).
func (m *Msg) Encode() []byte { return EncodeMsg(m) }

// checkField enforces field ownership: using another message's
// field handle is a programmer error and panics immediately
// instead of silently reading/writing nothing.
func (m *Msg) checkField(f Field) {
	if f.msg != m.Kind {
		panic(fmt.Sprintf("wire: field %s used on %s message", f, m.Kind))
	}
}

// specFor returns the schema row for f on this message, panicking
// if the handle is not in the schema.
func (m *Msg) specFor(f Field) FieldSpec {
	m.checkField(f)
	spec, ok := specOf(f)
	if !ok {
		panic(fmt.Sprintf("wire: field %d not in %s schema", f.num, m.Kind))
	}
	return spec
}

// valueMatchesSpec reports whether concrete value v may be stored
// under spec. KindMessage accepts message, opaque bytes, and
// varint forms (preserving that permissiveness keeps
// hand-assembled payloads encodable).
func valueMatchesSpec(spec FieldSpec, v Value) bool {
	switch spec.Kind {
	case KindVarint:
		_, ok := v.(VarintValue)
		return ok
	case KindString:
		_, ok := v.(StringValue)
		return ok
	case KindPacked:
		_, ok := v.(PackedValue)
		return ok
	case KindFixed:
		_, ok := v.(BytesValue)
		return ok
	case KindOpaque:
		switch v.(type) {
		case BytesValue, VarintValue:
			return true
		}
		return false
	case KindMessage:
		switch v.(type) {
		case MessageValue, BytesValue, VarintValue:
			return true
		}
		return false
	}
	return false
}

// Set replaces all occurrences of f with the single value v,
// validating the handle and value kind against the schema.
func (m *Msg) Set(f Field, v Value) {
	spec := m.specFor(f)
	if !valueMatchesSpec(spec, v) {
		panic(fmt.Sprintf("wire: value %T incompatible with %s (kind %d)", v, f, spec.Kind))
	}
	m.ensureSlot(f).vals = []Value{v}
}

// Add appends one occurrence of f, validating like Set.
func (m *Msg) Add(f Field, v Value) {
	spec := m.specFor(f)
	if !valueMatchesSpec(spec, v) {
		panic(fmt.Sprintf("wire: value %T incompatible with %s (kind %d)", v, f, spec.Kind))
	}
	slot := m.ensureSlot(f)
	slot.vals = append(slot.vals, v)
}

// Values returns a copy of all occurrences of f in order.
func (m *Msg) Values(f Field) []Value {
	if m == nil {
		return nil
	}
	m.checkField(f)
	vs := m.values(f)
	if len(vs) == 0 {
		return nil
	}
	out := make([]Value, len(vs))
	copy(out, vs)
	return out
}

// GetString returns the first string value of f, or "".
func (m *Msg) GetString(f Field) string {
	if m == nil {
		return ""
	}
	m.checkField(f)
	if vs := m.values(f); len(vs) > 0 {
		if s, ok := vs[0].(StringValue); ok {
			return string(s)
		}
	}
	return ""
}

// GetVar returns the first varint value of f.
func (m *Msg) GetVar(f Field) (uint64, bool) {
	if m == nil {
		return 0, false
	}
	m.checkField(f)
	if vs := m.values(f); len(vs) > 0 {
		if u, ok := vs[0].(VarintValue); ok {
			return uint64(u), true
		}
	}
	return 0, false
}

// GetBytes returns the first bytes value of f, or nil.
func (m *Msg) GetBytes(f Field) []byte {
	if m == nil {
		return nil
	}
	m.checkField(f)
	if vs := m.values(f); len(vs) > 0 {
		if bs, ok := vs[0].(BytesValue); ok {
			return bs
		}
	}
	return nil
}

// GetPacked returns the first packed varint list of f, or nil.
func (m *Msg) GetPacked(f Field) []uint64 {
	if m == nil {
		return nil
	}
	m.checkField(f)
	if vs := m.values(f); len(vs) > 0 {
		if p, ok := vs[0].(PackedValue); ok {
			return p
		}
	}
	return nil
}

// GetMessage returns the first sub-message value of f, or nil.
func (m *Msg) GetMessage(f Field) *Msg {
	l := m.GetMessages(f)
	if len(l) > 0 {
		return l[0]
	}
	return nil
}

// GetMessages returns all sub-message values of f in order.
func (m *Msg) GetMessages(f Field) []*Msg {
	if m == nil {
		return nil
	}
	m.checkField(f)
	var out []*Msg
	for _, v := range m.values(f) {
		if mv, ok := v.(MessageValue); ok {
			out = append(out, mv.Msg)
		}
	}
	return out
}

// wireCompatible reports whether f's wire type is a legal
// encoding for the schema kind. A mismatch must be preserved
// verbatim in Msg.U instead of reinterpreted: reinterpreting
// discards the original wire type and the encoder then emits a
// different byte layout, corrupting round-trips.
func wireCompatible(spec FieldSpec, wireType int) bool {
	switch spec.Kind {
	case KindVarint:
		return wireType == 0
	case KindString, KindMessage:
		return wireType == 2
	case KindPacked:
		// Packed repeated fields accept both packed (2) and
		// unpacked (0) encodings; encoding canonicalizes to packed.
		return wireType == 2 || wireType == 0
	case KindFixed:
		return wireType == 5
	case KindOpaque:
		return wireType == 2 || wireType == 0
	}
	return wireType == 0
}

// DecodeMsg decodes bytes into a Msg guided by the schema for
// kind. Fields the schema does not claim — unknown numbers,
// wire-type mismatches — land in Msg.U verbatim. Decoding with
// MsgUnknown claims nothing: everything is preserved in U.
func DecodeMsg(data []byte, kind MessageKind) *Msg {
	m := NewMsg(kind)
	for _, f := range ParseFields(data) {
		spec, known := specAtNum(kind, f.Num)
		if !known || !wireCompatible(spec, f.Wire) {
			m.U = append(m.U, f)
			continue
		}
		var v Value
		switch spec.Kind {
		case KindString:
			if f.Wire == 2 {
				v = StringValue(string(f.Data))
			} else {
				v = VarintValue(f.Var)
			}
		case KindPacked:
			if f.Wire == 2 {
				v = PackedValue(unpackVarints(f.Data))
			} else {
				v = PackedValue{f.Var}
			}
		case KindMessage:
			if f.Wire == 2 {
				if _, hasSchema := Schemas[spec.Sub]; hasSchema {
					v = MessageValue{DecodeMsg(f.Data, spec.Sub)}
				} else {
					v = BytesValue(f.Data)
				}
			} else {
				v = VarintValue(f.Var)
			}
		case KindFixed:
			v = BytesValue(f.Data)
		case KindOpaque:
			if f.Wire == 2 {
				v = BytesValue(f.Data)
			} else {
				v = VarintValue(f.Var)
			}
		default: // KindVarint
			v = VarintValue(f.Var)
		}
		slot := m.ensureSlot(spec.Field)
		slot.vals = append(slot.vals, v)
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

// EncodeMsg serialises a Msg using the schema for m.Kind;
// unknown fields are re-emitted verbatim. Output is canonical:
// fields in ascending number order (stable within a field), with
// preserved unknown fields interleaved by number. A nil Msg
// encodes as zero bytes instead of panicking: encoding must never
// crash the whole compile for an unsupported subtree;
// producers report such subtrees as diagnostics upstream.
//
// Values whose concrete type cannot be encoded under their
// field's schema kind are skipped (hand-assembled Msgs only;
// Set/Add already reject them for built messages). A
// KindFixed value that is not exactly 4 bytes is skipped rather
// than emitting malformed bytes.
func EncodeMsg(m *Msg) []byte {
	if m == nil {
		return nil
	}
	var scratch [][]byte
	return encodeMsgInto(nil, m, 0, &scratch)
}

// encodeMsgInto is EncodeMsg's worker: nested message
// payloads encode into depth-indexed scratch buffers reused
// across siblings (profile: per-message payload allocation
// dominated encode allocations). Scratch buffers are only
// read (appended to dst) before reuse at the same depth.
func encodeMsgInto(dst []byte, m *Msg, depth int, scratch *[][]byte) []byte {
	// V is kept sorted by field number (see Msg); hand-built
	// messages with unsorted V fall back to a sorted copy so
	// output stays canonical either way.
	entries := m.V
	if !slices.IsSortedFunc(entries, func(a, b fieldValues) int {
		return cmp.Compare(a.field.num, b.field.num)
	}) {
		entries = slices.Clone(entries)
		slices.SortStableFunc(entries, func(a, b fieldValues) int {
			return cmp.Compare(a.field.num, b.field.num)
		})
	}
	// Unknown fields interleave by number. The previous
	// collect-then-stable-sort emitted known-field values
	// first on ties; the merge below preserves that order
	// exactly while writing straight into the output buffer
	// (one pass, no per-value intermediates).
	unknown := m.U
	if len(unknown) > 1 {
		unknown = append([]RawField(nil), m.U...)
		slices.SortStableFunc(unknown, func(a, b RawField) int { return cmp.Compare(a.Num, b.Num) })
	}
	buf := dst
	var packed []byte
	ui := 0
	for _, e := range entries {
		f := e.field
		for ui < len(unknown) && unknown[ui].Num < f.num {
			buf = appendRawField(buf, unknown[ui])
			ui++
		}
		spec, known := specOf(f)
		for _, v := range e.vals {
			if known {
				buf = appendEncodedValue(buf, spec, v, &packed, depth, scratch)
			} else {
				buf = appendLooseValue(buf, f, v, &packed, depth, scratch)
			}
		}
	}
	for ; ui < len(unknown); ui++ {
		buf = appendRawField(buf, unknown[ui])
	}
	return buf
}

// appendRawField encodes one raw field (tag + payload) — the
// single framing owner shared by EncodeFields and EncodeMsg.
func appendRawField(dst []byte, f RawField) []byte {
	dst = AppendVarint(dst, uint64(f.Num<<3|f.Wire))
	switch f.Wire {
	case 0:
		dst = AppendVarint(dst, f.Var)
	case 2:
		dst = AppendVarint(dst, uint64(len(f.Data)))
		dst = append(dst, f.Data...)
	case 5, 1:
		dst = append(dst, f.Data...)
	}
	return dst
}

// appendEncodedValue appends one value under its schema spec
// directly to dst; unencodable concrete types append nothing
// (the previous encodeValue returned nil for them). packed is
// reusable scratch for KindPacked payloads.
func appendEncodedValue(dst []byte, spec FieldSpec, v Value, packed *[]byte, depth int, scratch *[][]byte) []byte {
	num := spec.Field.num
	switch spec.Kind {
	case KindString:
		s, ok := v.(StringValue)
		if !ok {
			return dst
		}
		dst = AppendVarint(dst, uint64(num<<3|2))
		dst = AppendVarint(dst, uint64(len(s)))
		return append(dst, s...)
	case KindPacked:
		list, ok := v.(PackedValue)
		if !ok {
			return dst
		}
		*packed = (*packed)[:0]
		for _, x := range list {
			*packed = AppendVarint(*packed, uint64(x))
		}
		dst = AppendVarint(dst, uint64(num<<3|2))
		dst = AppendVarint(dst, uint64(len(*packed)))
		return append(dst, (*packed)...)
	case KindMessage:
		switch t := v.(type) {
		case MessageValue:
			for len(*scratch) <= depth {
				*scratch = append(*scratch, nil)
			}
			tmp := encodeMsgInto((*scratch)[depth][:0], t.Msg, depth+1, scratch)
			(*scratch)[depth] = tmp
			dst = AppendVarint(dst, uint64(num<<3|2))
			dst = AppendVarint(dst, uint64(len(tmp)))
			return append(dst, tmp...)
		case BytesValue:
			dst = AppendVarint(dst, uint64(num<<3|2))
			dst = AppendVarint(dst, uint64(len(t)))
			return append(dst, t...)
		case VarintValue:
			dst = AppendVarint(dst, uint64(num<<3|0))
			return AppendVarint(dst, uint64(t))
		}
		return dst
	case KindFixed:
		bs, ok := v.(BytesValue)
		if !ok || len(bs) != 4 {
			return dst
		}
		dst = AppendVarint(dst, uint64(num<<3|5))
		return append(dst, bs...)
	case KindOpaque:
		switch t := v.(type) {
		case BytesValue:
			dst = AppendVarint(dst, uint64(num<<3|2))
			dst = AppendVarint(dst, uint64(len(t)))
			return append(dst, t...)
		case VarintValue:
			dst = AppendVarint(dst, uint64(num<<3|0))
			return AppendVarint(dst, uint64(t))
		}
		return dst
	default: // KindVarint
		u, ok := v.(VarintValue)
		if !ok {
			return dst
		}
		dst = AppendVarint(dst, uint64(num<<3|0))
		return AppendVarint(dst, uint64(u))
	}
}

// appendLooseValue encodes a value whose field is not in the
// schema (hand-assembled Msg bypassing Set): the concrete type
// decides the wire shape, so nothing is silently dropped.
func appendLooseValue(dst []byte, f Field, v Value, packed *[]byte, depth int, scratch *[][]byte) []byte {
	switch t := v.(type) {
	case VarintValue:
		dst = AppendVarint(dst, uint64(f.num<<3|0))
		return AppendVarint(dst, uint64(t))
	case StringValue:
		dst = AppendVarint(dst, uint64(f.num<<3|2))
		dst = AppendVarint(dst, uint64(len(t)))
		return append(dst, t...)
	case BytesValue:
		dst = AppendVarint(dst, uint64(f.num<<3|2))
		dst = AppendVarint(dst, uint64(len(t)))
		return append(dst, t...)
	case PackedValue:
		*packed = (*packed)[:0]
		for _, x := range t {
			*packed = AppendVarint(*packed, uint64(x))
		}
		dst = AppendVarint(dst, uint64(f.num<<3|2))
		dst = AppendVarint(dst, uint64(len(*packed)))
		return append(dst, (*packed)...)
	case MessageValue:
		for len(*scratch) <= depth {
			*scratch = append(*scratch, nil)
		}
		tmp := encodeMsgInto((*scratch)[depth][:0], t.Msg, depth+1, scratch)
		(*scratch)[depth] = tmp
		dst = AppendVarint(dst, uint64(f.num<<3|2))
		dst = AppendVarint(dst, uint64(len(tmp)))
		return append(dst, tmp...)
	}
	return dst
}

// GenericDeclarationName renders a Declare=16 generic type
// declaration's structural name from its tag/arguments
// (List/Map by family tag). Single owner — validate and
// parity must not re-derive this rendering.
func GenericDeclarationName(m *Msg) string {
	tag, _ := m.GetVar(UgcType_GenericsID)
	t0, _ := m.GetVar(UgcType_T0ID)
	t1, _ := m.GetVar(UgcType_T1ID)
	switch {
	case tag == 1 && t1 == 0:
		return fmt.Sprintf("struct:List<%d>", t0)
	case tag == 216:
		return fmt.Sprintf("struct:Map<%d,%d>", t0, t1)
	default:
		return fmt.Sprintf("struct:generic:%d<%d,%d>", tag, t0, t1)
	}
}

// DecodeBlob decodes a wrapped UGC blob: it requires the
// envelope (field 2, length-delimited) and a non-empty payload,
// then schema-decodes. Returns nil when the envelope is absent
// or the payload is empty. Single owner — validate and parity
// must not re-implement envelope decoding.
func DecodeBlob(data []byte, kind MessageKind) *Msg {
	for _, f := range ParseFields(data) {
		if f.Num == 2 && f.Wire == 2 {
			inner := f.Data
			if len(inner) == 0 {
				return nil
			}
			return DecodeMsg(inner, kind)
		}
	}
	return nil
}

// UnwrapBlob returns field 2 (ContentData) payload of a
// UGCVersionControlData blob, or data unchanged when absent.
func UnwrapBlob(data []byte) []byte {
	for _, f := range ParseFields(data) {
		if f.Num == 2 && f.Wire == 2 {
			return f.Data
		}
	}
	return data
}

// WrapBlob wraps a graph payload in the compiled-blob envelope
// (inverse of UnwrapBlob).
func WrapBlob(inner []byte) []byte {
	return EncodeFields([]RawField{{Num: 2, Wire: 2, Data: inner}})
}
