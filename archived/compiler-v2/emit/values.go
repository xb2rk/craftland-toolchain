package emit

import (
	"strings"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/ir"
)

func (e *emitter) fillVarValue(m *contract.WireMessage, v ir.Value) {
	switch v.Kind {
	case ir.ValueInt:
		if v.Boxed {
			e.set(m, "VarValue", "IsInt64", contract.IntVal(1))
			if v.Int != 0 {
				e.set(m, "VarValue", "Int64Value", contract.IntVal(v.Int))
				m.Order = []contract.FieldNo{e.no("VarValue", "Int64Value"), e.no("VarValue", "IsInt64")}
			}
		} else {
			e.set(m, "VarValue", "IntValue", contract.IntVal(v.Int))
		}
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
		// Selector position quirk (V1 lowerBinary): compare/arithmetic
		// interleave [left, selector, right]; bitwise appends it last.
		caller.Fields = append(caller.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Binary.Left)})
		if opName != dialect.OpBitwiseCommon {
			caller.Fields = append(caller.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.intVarValue(selector)})
		}
		caller.Fields = append(caller.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Binary.Right)})
		if opName == dialect.OpBitwiseCommon {
			caller.Fields = append(caller.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.intVarValue(selector)})
		}
		retID := int64(e.abi.TypeNumber)
		switch opName {
		case dialect.OpBitwiseCommon:
			if cs, ok := e.lookup.CarrierByName("int"); ok {
				retID = int64(cs.ID)
			}
		case dialect.OpCompare:
			if cs, ok := e.lookup.CarrierByName("bool"); ok {
				retID = int64(cs.ID)
			}
		}
		e.set(&caller, "FuncCaller", "ReturnType", contract.IntVal(retID))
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
				e.set(m, "VarValue", "IsList", contract.IntVal(1))
				m.Order = []contract.FieldNo{e.no("VarValue", "ListValue"), e.no("VarValue", "IsList")}
			}
		}
	case ir.ValueUnary:
		if v.Unary != nil {
			caller := contract.WireMessage{Schema: e.schemaID("FuncCaller")}
			var opName dialect.OpcodeName
			var retCarrier string
			switch v.Unary.Op {
			case ir.UnNot:
				opName, retCarrier = dialect.OpNot, "bool"
			case ir.UnBitNot:
				opName, retCarrier = dialect.OpBitwiseNot, "int"
			default:
				_ = e.diags.Add(contract.Diagnostic{
					Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
					Phase: contract.PhaseEmit, Message: "emit: unary op without wire shape (minus desugars in lower)",
				})
				break
			}
			e.set(&caller, "FuncCaller", "ID", contract.StrVal(v.Span))
			e.set(&caller, "FuncCaller", "Name", contract.StrVal("Invoke "+strings.TrimPrefix(string(opName), "Op")))
			e.set(&caller, "FuncCaller", "Type", contract.IntVal(e.opcode(opName)))
			caller.Fields = append(caller.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(v.Unary.X)})
			if cs, ok := e.lookup.CarrierByName(retCarrier); ok {
				e.set(&caller, "FuncCaller", "ReturnType", contract.IntVal(int64(cs.ID)))
			}
			m.Fields = append(m.Fields, contract.Field{No: e.no("VarValue", "FuncValue"), Value: contract.MsgVal(caller)})
		}
	case ir.ValueMapLit:
		if v.MapLit != nil {
			mv := contract.WireMessage{Schema: e.schemaID("MapValue")}
			for _, k := range v.MapLit.Keys {
				mv.Fields = append(mv.Fields, contract.Field{No: e.no("MapValue", "Keys"), Value: e.paramValue(k)})
			}
			for _, val := range v.MapLit.Values {
				mv.Fields = append(mv.Fields, contract.Field{No: e.no("MapValue", "Values"), Value: e.paramValue(val)})
			}
			e.set(m, "VarValue", "IsMap", contract.IntVal(1))
			e.set(m, "VarValue", "MapValue", contract.MsgVal(mv))
		}
	case ir.ValueComposite:
		for _, ch := range v.Children {
			m.Fields = append(m.Fields, contract.Field{No: e.no("VarValue", "ListValue"), Value: e.paramValue(ch)})
		}
		e.set(m, "VarValue", "IsList", contract.IntVal(1))
		if len(m.Fields) > 1 {
			m.Order = []contract.FieldNo{e.no("VarValue", "ListValue"), e.no("VarValue", "IsList")}
		}
	// Transitional shapes kept only where lower has no resolved ABI
	// yet: property/graph-field/vector-axis reads keep the NameRef
	// shape (see DEBT in docs/WIRE-SHAPE.md §13). Collection reads
	// and enum values now emit their resolved stock shapes.
	case ir.ValueCollectionRead:
		if v.CollectionRead != nil {
			cr := v.CollectionRead
			if cr.ReadName == "" || cr.ReadID == 0 {
				_ = e.diags.Add(contract.Diagnostic{
					Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
					Phase: contract.PhaseEmit, Message: "emit: collection read without resolved mirror API",
				})
				break
			}
			caller := contract.WireMessage{Schema: e.schemaID("FuncCaller")}
			e.set(&caller, "FuncCaller", "ID", contract.StrVal(v.Span))
			e.set(&caller, "FuncCaller", "Name", contract.StrVal("Invoke "+cr.ReadName))
			e.set(&caller, "FuncCaller", "Type", contract.IntVal(int64(cr.ReadID)))
			caller.Fields = append(caller.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(cr.Target)})
			caller.Fields = append(caller.Fields, contract.Field{No: e.no("FuncCaller", "Params"), Value: e.paramValue(cr.Index)})
			e.set(m, "VarValue", "FuncValue", contract.MsgVal(caller))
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
