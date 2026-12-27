package emit

import (
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/ir"
)

func (e *emitter) valueCaller(v ir.Value, fallbackSpan string) contract.WireMessage {
	if v.Kind == ir.ValueCall && v.Call != nil {
		target := e.callerFor(v.Call, v.Span)
		return target
	}
	m := contract.WireMessage{Schema: e.schemaID("FuncCaller")}
	e.set(&m, "FuncCaller", "ID", contract.StrVal(firstNonEmpty(v.Span, fallbackSpan)))
	e.set(&m, "FuncCaller", "ReturnType", contract.IntVal(int64(e.abi.RetSub)))
	return m
}

func (e *emitter) callerFor(c *ir.CallValue, span string) contract.WireMessage {
	m := contract.WireMessage{Schema: e.schemaID("FuncCaller")}
	id := firstNonEmpty(span, c.Target.Span)
	e.set(&m, "FuncCaller", "ID", contract.StrVal(id))
	e.set(&m, "FuncCaller", "Name", contract.StrVal("Invoke "+c.Target.Name))
	var opName dialect.OpcodeName
	switch c.Target.Kind {
	case ir.CallLocal:
		opName = dialect.OpInvokeLocalFunc
	case ir.CallGraph:
		opName = dialect.OpInvokeGraphFunc
	default:
		opName = dialect.OpInvokeLocalFunc
	}
	e.set(&m, "FuncCaller", "Type", contract.IntVal(e.opcode(opName)))
	switch c.Target.Kind {
	case ir.CallLocal:
		if c.Target.Span != "" {
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.strVarValue(c.Target.Span)})
		}
	case ir.CallGraph:
		// Stock graph call shape: GlobalEntity receiver, ": "+graphID,
		// target func span, and an arg-list VarValue (f1=1 when empty).
		recv := contract.WireMessage{Schema: e.schemaID("FuncCaller")}
		e.set(&recv, "FuncCaller", "ID", contract.StrVal(id))
		e.set(&recv, "FuncCaller", "Name", contract.StrVal("Invoke GetGlobalEntity"))
		e.set(&recv, "FuncCaller", "Type", contract.IntVal(e.opcode(dialect.OpGlobalEntity)))
		e.set(&recv, "FuncCaller", "ReturnType", contract.IntVal(int64(e.abi.TypeEntity)))
		recvVal := contract.WireMessage{Schema: e.schemaID("VarValue")}
		e.set(&recvVal, "VarValue", "FuncValue", contract.MsgVal(recv))
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: contract.MsgVal(recvVal)})
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: contract.StrVal(": " + c.Target.Graph)})
		if c.Target.Span != "" {
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.strVarValue(c.Target.Span)})
		}
		box := contract.WireMessage{Schema: e.schemaID("VarValue")}
		for _, a := range c.Args {
			box.Fields = append(box.Fields, contract.Field{No: e.no("VarValue", "ListValue"), Value: e.paramValue(a)})
		}
		e.set(&box, "VarValue", "IsList", contract.IntVal(1))
		box.Order = []contract.FieldNo{e.no("VarValue", "ListValue"), e.no("VarValue", "IsList")}
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: contract.MsgVal(box)})
	}
	if c.Target.Kind != ir.CallGraph && len(c.Args) > 0 {
		box := contract.WireMessage{Schema: e.schemaID("VarValue")}
		for _, a := range c.Args {
			box.Fields = append(box.Fields, contract.Field{No: e.no("VarValue", "ListValue"), Value: e.paramValue(a)})
		}
		e.set(&box, "VarValue", "IsList", contract.IntVal(1))
		box.Order = []contract.FieldNo{e.no("VarValue", "ListValue"), e.no("VarValue", "IsList")}
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: contract.MsgVal(box)})
	}
	ret := int64(e.abi.RetSub)
	if c.Target.ReturnType != 0 {
		ret = int64(c.Target.ReturnType)
	}
	e.set(&m, "FuncCaller", "ReturnType", contract.IntVal(ret))
	return m
}
