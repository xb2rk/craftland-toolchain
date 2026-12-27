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

// callOperands merges positional args and out-var arguments in
// source order. Out operands render as declaration-span strings
// (V1 LowerOperand OutName case).
func (e *emitter) callOperands(c *ir.CallValue) []contract.FieldValue {
	total := len(c.Args) + len(c.Outs)
	byIndex := make(map[int]ir.OutArg, len(c.Outs))
	allZero := len(c.Outs) > 1
	for _, o := range c.Outs {
		if o.Index != 0 {
			allZero = false
		}
	}
	for i, o := range c.Outs {
		idx := o.Index
		if allZero {
			idx = len(c.Args) + i
		}
		byIndex[idx] = o
	}
	out := make([]contract.FieldValue, 0, total)
	argi := 0
	for i := 0; i < total; i++ {
		if o, ok := byIndex[i]; ok {
			// Out locals become readable slots; later reads carry
			// this declaration span (stock GetLocalVarByIndex param 2).
			if o.Span != "" {
				if e.localDecls == nil {
					e.localDecls = map[ir.SlotID]string{}
				}
				e.localDecls[o.Slot] = o.Span
			}
			out = append(out, e.strVarValue(o.Span))
			continue
		}
		if argi < len(c.Args) {
			out = append(out, e.paramValue(c.Args[argi]))
			argi++
		}
	}
	return out
}

func (e *emitter) argListValue(operands []contract.FieldValue) contract.FieldValue {
	box := contract.WireMessage{Schema: e.schemaID("VarValue")}
	for _, op := range operands {
		box.Fields = append(box.Fields, contract.Field{No: e.no("VarValue", "ListValue"), Value: op})
	}
	e.set(&box, "VarValue", "IsList", contract.IntVal(1))
	box.Order = []contract.FieldNo{e.no("VarValue", "ListValue"), e.no("VarValue", "IsList")}
	return contract.MsgVal(box)
}

// callerFor emits one call site in stock shape (V1 lowerCall):
// builtin calls carry raw operands and the mirror API ID; local,
// graph and indirect calls carry a final arg-list VarValue.
func (e *emitter) callerFor(c *ir.CallValue, span string) contract.WireMessage {
	m := contract.WireMessage{Schema: e.schemaID("FuncCaller")}
	id := firstNonEmpty(span, c.Target.Span)
	if (c.Target.Kind == ir.CallBuiltin || c.Target.Kind == ir.CallIndirect) && c.PrefixSpan != "" {
		id = c.PrefixSpan
	}
	e.set(&m, "FuncCaller", "ID", contract.StrVal(id))
	e.set(&m, "FuncCaller", "Name", contract.StrVal("Invoke "+c.Target.Name))
	operands := e.callOperands(c)
	appendParam := func(v contract.FieldValue) {
		m.Fields = append(m.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: v})
	}
	switch c.Target.Kind {
	case ir.CallBuiltin:
		if c.Target.BuiltinID == 0 {
			_ = e.diags.Add(contract.Diagnostic{
				Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
				Phase: contract.PhaseEmit, Message: "emit: builtin call " + c.Target.Name + " without mirror API ID",
			})
		}
		e.set(&m, "FuncCaller", "Type", contract.IntVal(int64(c.Target.BuiltinID)))
		for _, op := range operands {
			appendParam(op)
		}
	case ir.CallGraph:
		opName := dialect.OpInvokeGraphFunc
		if c.Mode == ir.CallStart {
			opName = dialect.OpStartGraphFunc
		}
		e.set(&m, "FuncCaller", "Type", contract.IntVal(e.opcode(opName)))
		// Stock graph call shape: GlobalEntity receiver, ": "+graphID,
		// target func span, and an arg-list VarValue (f1=1 when empty).
		recv := contract.WireMessage{Schema: e.schemaID("FuncCaller")}
		e.set(&recv, "FuncCaller", "ID", contract.StrVal(id))
		e.set(&recv, "FuncCaller", "Name", contract.StrVal("Invoke GetGlobalEntity"))
		e.set(&recv, "FuncCaller", "Type", contract.IntVal(e.opcode(dialect.OpGlobalEntity)))
		e.set(&recv, "FuncCaller", "ReturnType", contract.IntVal(int64(e.abi.TypeEntity)))
		recvVal := contract.WireMessage{Schema: e.schemaID("VarValue")}
		e.set(&recvVal, "VarValue", "FuncValue", contract.MsgVal(recv))
		appendParam(contract.MsgVal(recvVal))
		appendParam(contract.StrVal(": " + c.Target.Graph))
		if c.Target.Span != "" {
			appendParam(e.strVarValue(c.Target.Span))
		}
		appendParam(e.argListValue(operands))
	case ir.CallIndirect:
		opName := dialect.InvokeFunctionValue
		if c.Mode == ir.CallStart {
			opName = dialect.StartFunctionValue
		}
		e.set(&m, "FuncCaller", "Type", contract.IntVal(e.opcode(opName)))
		if c.Receiver != nil {
			appendParam(e.paramValue(*c.Receiver))
		} else {
			_ = e.diags.Add(contract.Diagnostic{
				Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
				Phase: contract.PhaseEmit, Message: "emit: indirect call without receiver",
			})
		}
		appendParam(e.argListValue(operands))
	default:
		// CallLocal (and hand-built IR with Kind unset, treated as local).
		opName := dialect.OpInvokeLocalFunc
		if c.Mode == ir.CallStart {
			opName = dialect.OpInvokeLocalFuncAsync
		}
		e.set(&m, "FuncCaller", "Type", contract.IntVal(e.opcode(opName)))
		if c.Target.Span != "" {
			appendParam(e.strVarValue(c.Target.Span))
		}
		if c.Target.Kind == ir.CallLocal || len(operands) > 0 {
			appendParam(e.argListValue(operands))
		}
	}
	ret := int64(e.abi.RetSub)
	if c.Target.ReturnType != 0 {
		ret = int64(c.Target.ReturnType)
	}
	e.set(&m, "FuncCaller", "ReturnType", contract.IntVal(ret))
	return m
}
