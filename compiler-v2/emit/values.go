package emit

import (
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/ir"
)

func (e *emitter) fillVarValue(m *contract.WireMessage, v ir.Value) {
	switch v.Kind {
	case ir.ValueInt:
		e.set(m, "VarValue", "IntValue", contract.IntVal(v.Int))
	case ir.ValueFloat:
		e.set(m, "VarValue", "FloatValue", contract.FloatVal(v.Float))
	case ir.ValueBool:
		b := int64(0)
		if v.Bool {
			b = 1
		}
		e.set(m, "VarValue", "BoolValue", contract.IntVal(b))
	case ir.ValueString:
		e.set(m, "VarValue", "StringValue", contract.StrVal(v.Str))
	case ir.ValueNameRef:
		// Stock encodes a name reference as VarValue.f3{FuncCaller}.
		caller := contract.WireMessage{Schema: e.schemaID("FuncCaller")}
		if fs, ok := e.fieldSpans[v.RefName]; ok {
			e.set(&caller, "FuncCaller", "ID", contract.StrVal(firstNonEmpty(v.Span, fs)))
			e.set(&caller, "FuncCaller", "Name", contract.StrVal("Invoke GetSelfGraphProperty"))
			e.set(&caller, "FuncCaller", "Type", contract.IntVal(e.opcode(dialect.OpGetSelfGraphProperty)))
			e.set(&caller, "FuncCaller", "Params", e.strVarValue(fs))
		} else {
			e.set(&caller, "FuncCaller", "ID", contract.StrVal(v.Span))
			e.set(&caller, "FuncCaller", "Name", contract.StrVal("Invoke GetLocalVarByIndex"))
			e.set(&caller, "FuncCaller", "Type", contract.IntVal(e.opcode(dialect.OpGetLocalVarByIndex)))
			e.set(&caller, "FuncCaller", "Params", e.intVarValue(int64(v.RefSlot)))
			if ds, ok := e.localDecls[v.RefSlot]; ok {
				e.set(&caller, "FuncCaller", "Params", e.strVarValue(ds))
			}

		}
		m.Fields = append(m.Fields, contract.Field{No: e.no("VarValue", "FuncValue"), Value: contract.MsgVal(caller)})
	case ir.ValueCall:
		if v.Call != nil {
			m.Fields = append(m.Fields, contract.Field{No: e.no("VarValue", "FuncValue"), Value: contract.MsgVal(e.callerFor(v.Call, v.Span))})
		}
	case ir.ValueBinary:
		caller := contract.WireMessage{Schema: e.schemaID("FuncCaller")}
		opName, selector := e.binaryWire(v.Binary)
		// Stock Pos quirk (V1 bind/operators.go:99): only bitwise
		// operators use the left operand's span; arithmetic, compare
		// and concat keep the operator token span.
		span := v.Span
		if opName == dialect.OpBitwiseCommon && v.Binary != nil {
			if ls := leftmostSpan(v.Binary.Left); ls != "" {
				span = ls
			}
		}
		e.set(&caller, "FuncCaller", "ID", contract.StrVal(span))
		e.set(&caller, "FuncCaller", "Name", contract.StrVal("Invoke "+string(opName)[2:]))
		e.set(&caller, "FuncCaller", "Type", contract.IntVal(e.opcode(opName)))
		caller.Fields = append(caller.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Binary.Left)})
		caller.Fields = append(caller.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.intVarValue(selector)})
		caller.Fields = append(caller.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Binary.Right)})
		e.set(&caller, "FuncCaller", "ReturnType", contract.IntVal(int64(e.abi.TypeNumber)))
		m.Fields = append(m.Fields, contract.Field{No: e.no("VarValue", "FuncValue"), Value: contract.MsgVal(caller)})
	case ir.ValueVectorLit:
		if v.Vector != nil {
			if payload, ok := vectorLiteralPayload(v.Vector); ok {
				field := v.Vector.Kind + "Value"
				if no := e.no("VarValue", field); no != 0 {
					m.Fields = append(m.Fields, contract.Field{No: no, Value: contract.BytesVal(payload)})
				} else {
					_ = e.diags.Add(contract.Diagnostic{
						Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
						Phase: contract.PhaseEmit, Message: "emit: unknown VarValue field " + field,
					})
				}
			} else {
				// Non-literal components keep the composite shape
				// (transitional; stock lowers these via callers).
				for _, ch := range v.Vector.Items {
					m.Fields = append(m.Fields, contract.Field{No: e.no("VarValue", "ListValue"), Value: e.paramValue(ch)})
				}
			}
		}
	case ir.ValueComposite:
		for _, ch := range v.Children {
			m.Fields = append(m.Fields, contract.Field{No: e.no("VarValue", "ListValue"), Value: e.paramValue(ch)})
		}
	// Transitional G5 shapes: emit the pre-G5 wire form until G6 replaces
	// this package. Collection reads keep the legacy "Get" call shape,
	// property/graph-field/vector-axis reads keep the NameRef shape, enum
	// values keep their scalar shape, locstrings keep the composite shape.
	case ir.ValueCollectionRead:
		if v.CollectionRead != nil {
			legacy := ir.Value{Kind: ir.ValueCall, Span: v.Span, Call: &ir.CallValue{
				Target: ir.CallTarget{Kind: ir.CallBuiltin, Name: "Get", Span: v.Span},
				Args:   []ir.Value{v.CollectionRead.Target, v.CollectionRead.Index},
			}}
			e.fillVarValue(m, legacy)
		}
	case ir.ValueProperty:
		if v.Property != nil {
			e.fillVarValue(m, ir.Value{Kind: ir.ValueNameRef, RefName: v.Property.Owner + "." + v.Property.Name, Span: v.Span})
		}
	case ir.ValueGraphField:
		if v.GraphField != nil {
			e.fillVarValue(m, ir.Value{Kind: ir.ValueNameRef, RefName: v.GraphField.Name, Span: v.Span})
		}
	case ir.ValueVectorAxis:
		if v.VectorAxis != nil {
			e.fillVarValue(m, ir.Value{Kind: ir.ValueNameRef, RefName: v.VectorAxis.Axis, Span: v.Span})
		}
	case ir.ValueEnum:
		if v.Enum != nil {
			sc := v.Enum.Value
			switch {
			case sc.IsString:
				e.set(m, "VarValue", "StringValue", contract.StrVal(sc.Str))
			case sc.Carrier == "float":
				e.set(m, "VarValue", "FloatValue", contract.FloatVal(sc.Float))
			case sc.Carrier == "bool":
				b := int64(0)
				if sc.Bool {
					b = 1
				}
				e.set(m, "VarValue", "BoolValue", contract.IntVal(b))
			default:
				// int and Color carriers both travel as IntValue
				// (Color decoded to its packed integer in lower).
				e.set(m, "VarValue", "IntValue", contract.IntVal(sc.Int))
			}
		}
	case ir.ValueLocString:
		// Stock shape (V1 emit_lower.go): ListValue [text, args] plus the
		// "@LOC_STRING_V2" marker field (VarValue f12).
		if v.LocString != nil {
			m.Fields = append(m.Fields, contract.Field{No: e.no("VarValue", "ListValue"), Value: e.strVarValue(v.LocString.Key)})
			for _, ch := range v.LocString.Args {
				m.Fields = append(m.Fields, contract.Field{No: e.no("VarValue", "ListValue"), Value: e.paramValue(ch)})
			}
			if no := e.no("VarValue", "LocStringValue"); no != 0 {
				m.Fields = append(m.Fields, contract.Field{No: no, Value: contract.StrVal("@LOC_STRING_V2")})
			}
		}
	case ir.ValueFuncValue:
		if v.FuncValue != nil {
			e.fillVarValue(m, ir.Value{Kind: ir.ValueNameRef, RefName: v.FuncValue.Target.Name, Span: v.Span})
		}
	}
}
