package emit

import (
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/ir"
)

func (e *emitter) paramValue(v ir.Value) contract.FieldValue {
	m := contract.WireMessage{Schema: e.schemaID("VarValue")}
	e.fillVarValue(&m, v)
	return contract.MsgVal(m)
}

func (e *emitter) instr(ins ir.Instr, fn ir.Func) contract.WireMessage {
	m := contract.WireMessage{Schema: e.schemaID("FuncCaller")}
	var name, span string
	var opName dialect.OpcodeName
	switch v := ins.(type) {
	case *ir.ReturnInstr:
		name, opName, span = "Invoke ProcessCtlReturn", dialect.OpProcessCtlReturn, v.Span
		if v.Value != nil {
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(*v.Value)})
		} else {
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: contract.MsgVal(contract.WireMessage{Schema: e.schemaID("VarValue")})})
		}
	case *ir.LocalDeclInstr:
		e.localDecls[v.Slot] = v.Span
		name, opName, span = "Invoke DefLocalVar", dialect.OpDefLocalVar, v.Span
		// Stock DefLocalVar param sequence: span VarValue, init param
		// (raw empty string for nil init; carrier zero when no init —
		// V1 lowerLocal always lowers the bound value operand), then
		// the local's type-info VarValue: BoxedInt64Value(storageID)
		// — f17 present whenever the storage ID is nonzero, for
		// scalar-literal inits too.
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.strVarValue(v.Span)})
		switch {
		case v.Init != nil && v.Init.Kind == ir.ValueNil:
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: contract.StrVal("")})
		case v.Init != nil:
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(*v.Init)})
		default:
			zero := contract.WireMessage{Schema: e.schemaID("VarValue")}
			e.zeroVarValue(&zero, v.TypeName)
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: contract.MsgVal(zero)})
		}
		typeInfo := contract.WireMessage{Schema: e.schemaID("VarValue")}
		if v.StorageID != 0 {
			e.set(&typeInfo, "VarValue", "Int64Value", contract.IntVal(int64(v.StorageID)))
		}
		e.set(&typeInfo, "VarValue", "IsInt64", contract.IntVal(1))
		typeInfo.Order = []contract.FieldNo{e.no("VarValue", "Int64Value"), e.no("VarValue", "IsInt64")}
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: contract.MsgVal(typeInfo)})
		e.set(&m, "FuncCaller", "ReturnType", contract.IntVal(int64(e.abi.RetSub)))
	case *ir.AssignInstr:
		if fs, isField := e.localDeclSpan(v.Target); isField {
			name, opName, span = "Invoke SetSelfGraphProperty", dialect.OpSetSelfGraphProperty, v.Span
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.strVarValue(fs)})
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Value)})
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.zeroVarValueMsg()})
		} else {
			name, opName, span = "Invoke SetLocalVarByIndex", dialect.OpSetLocalVarByIndex, v.Span
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.intVarValue(int64(v.Target))})
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Value)})
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.zeroVarValueMsg()})
			if ds, ok := e.localDecls[v.Target]; ok {
				m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.strVarValue(ds)})
			}
		}
		e.set(&m, "FuncCaller", "ReturnType", contract.IntVal(int64(e.abi.RetSub)))
	case *ir.ExprInstr:
		return e.valueCaller(v.Value, v.Span)
	case *ir.IfInstr:
		// Stock shape (V1 control.go lowerBranches): one condition param per
		// arm (else arm condition is literal true), one CodeBlock body per arm.
		name, opName, span = "Invoke ProcessCtlIf", dialect.OpProcessCtlIf, v.Span
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Cond)})
		if len(v.Else) > 0 {
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(ir.Value{Kind: ir.ValueBool, Bool: true})})
		}
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "SubCallerData"), Value: contract.MsgVal(e.codeBlockCaller(v.Then, fn))})
		if len(v.Else) > 0 {
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "SubCallerData"), Value: contract.MsgVal(e.codeBlockCaller(v.Else, fn))})
		}
		e.set(&m, "FuncCaller", "ReturnType", contract.IntVal(int64(e.abi.RetSub)))
	case *ir.WhileInstr:
		name, opName, span = "Invoke ProcessCtlWhile", dialect.OpProcessCtlWhile, v.Span
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Cond)})
		for _, s := range v.Body {
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "SubCallerData"), Value: contract.MsgVal(e.instr(s, fn))})
		}
		e.set(&m, "FuncCaller", "ReturnType", contract.IntVal(int64(e.abi.RetSub)))
	case *ir.ForInstr:
		// Loop operands are Vars ++ Values (V1 lowerControl): iterator
		// declaration spans lead, then iterable/bound operands.
		if v.KeySpan != "" {
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.strVarValue(v.KeySpan)})
		}
		if v.ValueSpan != "" {
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.strVarValue(v.ValueSpan)})
		}
		if v.Iter.Kind != ir.ValueNone {
			name, opName, span = "Invoke ProcessCtlForLoopRange", dialect.OpProcessCtlForRange, v.Span
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Iter)})
		} else {
			name, opName, span = "Invoke ProcessCtlForIndex", dialect.OpProcessCtlForIndex, v.Span
			for _, b := range v.Bounds {
				m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(b)})
			}
		}
		if v.KeySpan != "" {
			e.localDecls[v.KeySlot] = v.KeySpan
		}
		if v.ValueSpan != "" {
			e.localDecls[v.ValueSlot] = v.ValueSpan
		}
		for _, s := range v.Body {
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "SubCallerData"), Value: contract.MsgVal(e.instr(s, fn))})
		}
		e.set(&m, "FuncCaller", "ReturnType", contract.IntVal(int64(e.abi.RetSub)))
	case *ir.BreakInstr:
		name, opName, span = "Invoke ProcessCtlBreak", dialect.OpProcessCtlBreak, v.Span
	case *ir.ContinueInstr:
		name, opName, span = "Invoke ProcessCtlContinue", dialect.OpProcessCtlContinue, v.Span
	case *ir.FieldAssignInstr:
		name, opName, span = "Invoke SetSelfGraphProperty", dialect.OpSetSelfGraphProperty, v.Span
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.strVarValue(v.Field)})
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Value)})
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.zeroVarValueMsg()})
		e.set(&m, "FuncCaller", "ReturnType", contract.IntVal(int64(e.abi.RetSub)))
	case *ir.IndexedAssignInstr:
		if v.Target.WriteName != "" && v.Target.WriteID != 0 {
			value := v.Value
			if v.Op != 0 {
				read := ir.Value{Kind: ir.ValueCollectionRead, CollectionRead: &v.Target, Span: v.Span}
				value = ir.Value{Kind: ir.ValueBinary, Span: v.Span, Binary: &ir.BinaryValue{Op: v.Op, Left: read, Right: v.Value}}
			}
			e.set(&m, "FuncCaller", "ID", contract.StrVal(v.Span))
			e.set(&m, "FuncCaller", "Name", contract.StrVal("Invoke "+v.Target.WriteName))
			e.set(&m, "FuncCaller", "Type", contract.IntVal(int64(v.Target.WriteID)))
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Target.Target)})
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Target.Index)})
			m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(value)})
			e.set(&m, "FuncCaller", "ReturnType", contract.IntVal(int64(e.abi.RetSub)))
			return m
		}
		_ = e.diags.Add(contract.Diagnostic{
			Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseEmit, Message: "emit: indexed assignment without resolved mirror API",
		})
		return m
	default:
		return m
	}
	e.set(&m, "FuncCaller", "ID", contract.StrVal(span))
	e.set(&m, "FuncCaller", "Name", contract.StrVal(name))
	e.set(&m, "FuncCaller", "Type", contract.IntVal(e.opcode(opName)))
	return m
}

// codeBlockCaller wraps one branch arm body in a CodeBlock caller
// (V1 control.go:178): Params = empty list VarValue, body as SubCallerData.
func (e *emitter) codeBlockCaller(body []ir.Instr, fn ir.Func) contract.WireMessage {
	m := contract.WireMessage{Schema: e.schemaID("FuncCaller")}
	span := ""
	if len(body) > 0 {
		span = e.instrSpan(body[0])
	}
	e.set(&m, "FuncCaller", "ID", contract.StrVal(span))
	e.set(&m, "FuncCaller", "Name", contract.StrVal("CodeBlock"))
	e.set(&m, "FuncCaller", "Type", contract.IntVal(e.opcode(dialect.OpCodeBlock)))
	emptyList := contract.WireMessage{Schema: e.schemaID("VarValue")}
	e.set(&emptyList, "VarValue", "IsList", contract.IntVal(1))
	m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: contract.MsgVal(emptyList)})
	for _, s := range body {
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "SubCallerData"), Value: contract.MsgVal(e.instr(s, fn))})
	}
	return m
}

func (e *emitter) instrSpan(ins ir.Instr) string {
	switch v := ins.(type) {
	case *ir.ReturnInstr:
		return v.Span
	case *ir.AssignInstr:
		return v.Span
	case *ir.ExprInstr:
		return v.Span
	case *ir.LocalDeclInstr:
		return v.Span
	case *ir.IfInstr:
		return v.Span
	case *ir.WhileInstr:
		return v.Span
	case *ir.ForInstr:
		return v.Span
	case *ir.BreakInstr:
		return v.Span
	case *ir.ContinueInstr:
		return v.Span
	case *ir.FieldAssignInstr:
		return v.Span
	case *ir.IndexedAssignInstr:
		return v.Span
	}
	return ""
}

func (e *emitter) localDeclSpan(slot ir.SlotID) (string, bool) {
	fs, ok := e.fieldSlots[slot]
	return fs, ok
}
