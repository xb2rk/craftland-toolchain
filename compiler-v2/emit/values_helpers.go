package emit

import (
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/ir"
)

func isScalarLiteral(v *ir.Value) bool {
	if v == nil {
		return false
	}
	switch v.Kind {
	case ir.ValueInt, ir.ValueFloat, ir.ValueBool, ir.ValueString:
		return true
	}
	return false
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
