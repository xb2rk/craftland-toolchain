package compwire

// Message is a schema-shaped wire message under construction or
// after decoding. Fields keep insertion order; encoding sorts by
// field number (stable), matching stock's field order. Unknown
// fields found during decoding are preserved verbatim in Unknown
// and re-emitted in field-number order among known fields.
type Message struct {
	Schema  string
	Fields  []Field
	Unknown []RawField
}

// Field is one typed field occurrence.
type Field struct {
	Num   int
	Kind  Kind
	Value Value
}

// Value carries exactly one representation, selected by Kind.
type Value struct {
	Var    uint64
	Str    string
	Msg    *Message
	Packed []uint64
	Bytes  []byte // KFixed (4 bytes) or KOpaque payload
}

// RawField is a preserved unknown wire field (any wire type).
type RawField struct {
	Num  int
	Wire int
	Var  uint64
	Data []byte
}

// NewMessage creates an empty message for a schema.
func NewMessage(schema string) *Message {
	return &Message{Schema: schema}
}

// Set replaces all occurrences of num with a single field.
func (m *Message) Set(num int, kind Kind, v Value) {
	out := m.Fields[:0]
	for _, f := range m.Fields {
		if f.Num != num {
			out = append(out, f)
		}
	}
	m.Fields = append(out, Field{Num: num, Kind: kind, Value: v})
}

// Add appends one occurrence of num (for repeated fields).
func (m *Message) Add(num int, kind Kind, v Value) {
	m.Fields = append(m.Fields, Field{Num: num, Kind: kind, Value: v})
}

// SetVar sets a varint field.
func (m *Message) SetVar(num int, v uint64) { m.Set(num, KVar, Value{Var: v}) }

// SetStr sets a string field.
func (m *Message) SetStr(num int, s string) { m.Set(num, KStr, Value{Str: s}) }

// SetMsg sets a sub-message field (replacing).
func (m *Message) SetMsg(num int, sub *Message) { m.Set(num, KMsg, Value{Msg: sub}) }

// AddMsg appends a sub-message occurrence.
func (m *Message) AddMsg(num int, sub *Message) { m.Add(num, KMsg, Value{Msg: sub}) }

// SetPacked sets a packed varint list field.
func (m *Message) SetPacked(num int, vs []uint64) {
	m.Set(num, KPacked, Value{Packed: append([]uint64(nil), vs...)})
}

// SetBytes sets a fixed/opaque byte field (copied).
func (m *Message) SetBytes(num int, kind Kind, b []byte) {
	m.Set(num, kind, Value{Bytes: append([]byte(nil), b...)})
}

// Var returns the first varint value of field num.
func (m *Message) Var(num int) (uint64, bool) {
	if m == nil {
		return 0, false
	}
	for _, f := range m.Fields {
		if f.Num == num && f.Kind == KVar {
			return f.Value.Var, true
		}
	}
	return 0, false
}

// Str returns the first string value of field num ("" if absent).
func (m *Message) Str(num int) string {
	if m == nil {
		return ""
	}
	for _, f := range m.Fields {
		if f.Num == num && f.Kind == KStr {
			return f.Value.Str
		}
	}
	return ""
}

// Msg returns the first sub-message of field num (nil if absent).
func (m *Message) Msg(num int) *Message {
	if m == nil {
		return nil
	}
	for _, f := range m.Fields {
		if f.Num == num && f.Kind == KMsg {
			return f.Value.Msg
		}
	}
	return nil
}

// Msgs returns all sub-messages of field num in order.
func (m *Message) Msgs(num int) []*Message {
	if m == nil {
		return nil
	}
	var out []*Message
	for _, f := range m.Fields {
		if f.Num == num && f.Kind == KMsg && f.Value.Msg != nil {
			out = append(out, f.Value.Msg)
		}
	}
	return out
}

// Packed returns the first packed list of field num.
func (m *Message) Packed(num int) []uint64 {
	if m == nil {
		return nil
	}
	for _, f := range m.Fields {
		if f.Num == num && f.Kind == KPacked {
			return f.Value.Packed
		}
	}
	return nil
}

// Bytes returns the first byte payload of field num.
func (m *Message) Bytes(num int) []byte {
	if m == nil {
		return nil
	}
	for _, f := range m.Fields {
		if f.Num == num && (f.Kind == KFixed || f.Kind == KOpaque) {
			return f.Value.Bytes
		}
	}
	return nil
}
