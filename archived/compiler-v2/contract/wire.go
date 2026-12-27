package contract

import (
	"fmt"
	"sort"
)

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
func (m MsgVal) Canonical() (MsgVal, error) {
	c, err := WireMessage(m).Canonical()
	return MsgVal(c), err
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
	// Order optionally pins stock-compatible emission order for fields whose
	// numeric order differs from the wire order (e.g. VarValue f2 before f1).
	// Fields not listed are emitted in numeric order afterwards.
	Order []FieldNo
}

// Canonical validates and returns a copy with fields sorted stably by number,
// including unknown fields. Duplicate field numbers, nil values or oversized
// lists fail closed rather than being silently canonicalized.
func (m WireMessage) Canonical() (WireMessage, error) {
	if err := m.Validate(); err != nil {
		return WireMessage{}, err
	}
	out := WireMessage{Schema: m.Schema, Fields: make([]Field, len(m.Fields))}
	copy(out.Fields, m.Fields)
	for i := range out.Fields {
		v, err := canonicalValue(out.Fields[i].Value)
		if err != nil {
			return WireMessage{}, err
		}
		out.Fields[i].Value = v
	}
	sort.SliceStable(out.Fields, func(i, j int) bool { return out.Fields[i].No < out.Fields[j].No })
	return out, nil
}

// Validate checks wire invariants recursively.
func (m WireMessage) Validate() error {
	seen := make(map[FieldNo]bool, len(m.Fields))
	for _, f := range m.Fields {
		if seen[f.No] || f.Value == nil {
			return fmt.Errorf("contract: duplicate or nil wire field %d", f.No)
		}
		seen[f.No] = true
		if err := validateValue(f.Value, 0); err != nil {
			return err
		}
	}
	return nil
}

const (
	maxWireDepth     = 64
	maxWireListItems = 1 << 20
)

func validateValue(v FieldValue, depth int) error {
	if depth > maxWireDepth {
		return fmt.Errorf("contract: wire nesting exceeds %d", maxWireDepth)
	}
	switch val := v.(type) {
	case MsgVal:
		return WireMessage(val).Validate()
	case ListVal:
		if len(val) > maxWireListItems {
			return fmt.Errorf("contract: wire list exceeds %d items", maxWireListItems)
		}
		for _, item := range val {
			if item == nil {
				return fmt.Errorf("contract: nil list item")
			}
			if err := validateValue(item, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func canonicalValue(v FieldValue) (FieldValue, error) {
	switch val := v.(type) {
	case MsgVal:
		c, err := WireMessage(val).Canonical()
		if err != nil {
			return nil, err
		}
		return MsgVal(c), nil
	case ListVal:
		out := make(ListVal, len(val))
		for i, item := range val {
			c, err := canonicalValue(item)
			if err != nil {
				return nil, err
			}
			out[i] = c
		}
		return out, nil
	default:
		return v, nil
	}
}
