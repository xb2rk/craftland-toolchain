package contract

import "sort"

// FieldValue is a sealed sum of wire value kinds. Because the interface has
// an unexported marker, only the concrete typed values below can implement it;
// callers cannot smuggle arbitrary any values into a wire message.
type FieldValue interface {
	isFieldValue()
}

type (
	IntVal   int64
	FloatVal float64
	StrVal   string
	BoolVal  bool
	BytesVal []byte
	MsgVal   WireMessage
	ListVal  []FieldValue
)

func (IntVal) isFieldValue()   {}
func (FloatVal) isFieldValue() {}
func (StrVal) isFieldValue()   {}
func (BoolVal) isFieldValue()  {}
func (BytesVal) isFieldValue() {}
func (MsgVal) isFieldValue()   {}
func (m MsgVal) Canonical() MsgVal {
	return MsgVal(WireMessage(m).Canonical())
}
func (ListVal) isFieldValue() {}

// Field is one numbered wire field. Unknown fields are retained verbatim so
// decode→encode roundtrips never drop data from a newer dialect.
type Field struct {
	No    FieldNo
	Value FieldValue
}

// WireMessage is an ordered field set. Canonical order is by field number.
type WireMessage struct {
	Schema SchemaID
	Fields []Field
}

// Canonical returns a copy with fields sorted stably by number, including
// unknown fields. Recursive canonicalization keeps nested messages ordered.
func (m WireMessage) Canonical() WireMessage {
	out := WireMessage{Schema: m.Schema, Fields: make([]Field, len(m.Fields))}
	copy(out.Fields, m.Fields)
	for i := range out.Fields {
		out.Fields[i].Value = canonicalValue(out.Fields[i].Value)
	}
	sort.SliceStable(out.Fields, func(i, j int) bool { return out.Fields[i].No < out.Fields[j].No })
	return out
}

func canonicalValue(v FieldValue) FieldValue {
	switch val := v.(type) {
	case MsgVal:
		return MsgVal(val.Canonical())
	case ListVal:
		out := make(ListVal, len(val))
		for i, item := range val {
			out[i] = canonicalValue(item)
		}
		return out
	default:
		return v
	}
}
