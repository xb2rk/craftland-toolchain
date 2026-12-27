package emit

import (
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/ir"
)

func (e *emitter) varDef(f ir.Field) contract.WireMessage {
	m := contract.WireMessage{Schema: e.schemaID("VarDef")}
	e.set(&m, "VarDef", "ID", contract.StrVal(f.Span))
	e.set(&m, "VarDef", "Name", contract.StrVal(f.Name))
	e.set(&m, "VarDef", "TypeID", contract.IntVal(int64(f.Type)))
	val := contract.WireMessage{Schema: e.schemaID("VarValue")}
	if f.Init != nil {
		e.fillVarValue(&val, *f.Init)
	} else {
		e.zeroVarValue(&val, f.TypeName)
	}
	m.Fields = append(m.Fields, contract.Field{No: e.no("VarDef", "Value"), Value: contract.MsgVal(val)})
	return m
}

func (e *emitter) funcCaller(fn ir.Func) contract.WireMessage {
	e.localDecls = map[ir.SlotID]string{}
	for _, p := range fn.Params {
		e.localDecls[p.Slot] = p.Span
	}
	e.retType = fn.ReturnType
	span := fn.NameSpan
	if span == "" {
		span = fn.Span
	}
	m := contract.WireMessage{Schema: e.schemaID("FuncCaller")}
	e.set(&m, "FuncCaller", "ID", contract.StrVal(span))
	e.set(&m, "FuncCaller", "Name", contract.StrVal(fn.Name))
	e.set(&m, "FuncCaller", "Type", contract.IntVal(e.opcode(dialect.OpCodeBlock)))
	// G-030: no-param marker {f1:1}; params packed as {f2: [span desc...], f1:1}.
	params := contract.WireMessage{Schema: e.schemaID("VarValue")}
	for _, p := range fn.Params {
		pv := contract.WireMessage{Schema: e.schemaID("VarValue")}
		e.set(&pv, "VarValue", "StringValue", contract.StrVal(p.Span))
		params.Fields = append(params.Fields, contract.Field{
			No: e.no("VarValue", "ListValue"), Value: contract.MsgVal(pv),
		})
	}
	e.set(&params, "VarValue", "IsList", contract.IntVal(1))
	params.Order = []contract.FieldNo{e.no("VarValue", "ListValue"), e.no("VarValue", "IsList")}
	m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: contract.MsgVal(params)})
	for _, ins := range fn.Body {
		caller := e.instr(ins, fn)
		if len(caller.Fields) == 0 {
			continue
		}
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "SubCallerData"), Value: contract.MsgVal(caller)})
	}
	for _, p := range fn.Params {
		dpi := contract.WireMessage{Schema: e.schemaID("FuncDefParam")}
		pid := int64(p.Type)
		if pid == 0 {
			pid = int64(e.abi.ObjectSymbolID)
		}
		e.set(&dpi, "FuncDefParam", "Type", contract.IntVal(pid))
		e.set(&dpi, "FuncDefParam", "OutType", contract.IntVal(pid))
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "DefParamInfos"), Value: contract.MsgVal(dpi)})
	}
	ret := int64(e.abi.RetVoid)
	if e.retType != 0 {
		ret = int64(e.retType)
	}
	e.set(&m, "FuncCaller", "ReturnType", contract.IntVal(ret))
	return m
}
