package emit

import (
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/ir"
)

// leftmostSpan returns the span of the leftmost leaf of a binary
// value tree (stock operand Pos semantics), falling back to the
// value's own span.
func leftmostSpan(v ir.Value) string {
	if v.Kind == ir.ValueBinary && v.Binary != nil {
		if s := leftmostSpan(v.Binary.Left); s != "" {
			return s
		}
	}
	return v.Span
}

func (e *emitter) strVarValue(s string) contract.FieldValue {
	m := contract.WireMessage{Schema: e.schemaID("VarValue")}
	e.set(&m, "VarValue", "StringValue", contract.StrVal(s))
	return contract.MsgVal(m)
}

func (e *emitter) intVarValue(v int64) contract.FieldValue {
	m := contract.WireMessage{Schema: e.schemaID("VarValue")}
	e.set(&m, "VarValue", "IntValue", contract.IntVal(v))
	return contract.MsgVal(m)
}

func (e *emitter) zeroVarValueMsg() contract.FieldValue {
	m := contract.WireMessage{Schema: e.schemaID("VarValue")}
	e.set(&m, "VarValue", "IntValue", contract.IntVal(0))
	return contract.MsgVal(m)
}

func (e *emitter) varValue(v ir.Value) contract.FieldValue {
	m := contract.WireMessage{Schema: e.schemaID("VarValue")}
	e.fillVarValue(&m, v)
	return contract.MsgVal(m)
}
