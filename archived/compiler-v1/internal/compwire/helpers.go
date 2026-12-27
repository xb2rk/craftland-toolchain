package compwire

// Generic wire Msg constructors shared by bind and emit lowering.
// These are the exact shapes the compiler helpers built inline for
// years; they live with the field constants so every zone encodes
// identically.

// NewMsg builds a Msg from a field map.
func NewMsg(fields map[int][]any) *Msg { return &Msg{V: fields} }

// V64 wraps a uint64 as a single-element field value list.
func V64(v uint64) []any { return []any{v} }

// S1 wraps a string as a single-element field value list.
func S1(s string) []any { return []any{s} }

// Sub wraps a sub-message as a single-element field value list.
func Sub(m *Msg) []any {
	if m == nil {
		return nil
	}
	return []any{m}
}

// MsgsToAny converts messages to the []any field representation.
func MsgsToAny(msgs []*Msg) []any {
	out := make([]any, len(msgs))
	for i, m := range msgs {
		out[i] = m
	}
	return out
}

// FuncVal builds a function-value VarValue wrapping a caller.
func FuncVal(caller *Msg) *Msg {
	return NewMsg(map[int][]any{VarValueFieldFuncValue: Sub(caller)})
}

// ListVal builds a list VarValue.
func ListVal(items []*Msg) *Msg {
	m := NewMsg(map[int][]any{1: V64(1)})
	if len(items) > 0 {
		m.V[VarValueFieldListValue] = MsgsToAny(items)
	}
	return m
}

// Caller builds a FuncCaller Msg. params are VarValue messages; subs
// are nested FuncCallers (field 5).
func Caller(idPos string, name string, typ uint64, params []*Msg, subs []*Msg) *Msg {
	m := &Msg{V: map[int][]any{
		FuncCallerFieldID:   S1(idPos),
		FuncCallerFieldName: S1(name),
		FuncCallerFieldType: V64(typ),
	}}
	if len(params) > 0 {
		m.V[FuncCallerFieldParams] = MsgsToAny(params)
	}
	if len(subs) > 0 {
		m.V[FuncCallerFieldSubCallerData] = MsgsToAny(subs)
	}
	return m
}
