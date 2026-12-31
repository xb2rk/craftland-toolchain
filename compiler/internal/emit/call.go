package emit

import (
	"path"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/wire"
)

// emitCall encodes one call by its recorded RefCall: builtin
// mirror APIs dispatch to their API ID, project funcs to the
// local/graph invoke opcodes with declaration positions, and
// func-typed values to the function-value opcodes. Mode
// (plain/start/wait) is the payload's, taken verbatim.
// isFuncTypeRef reports an inline func type or a named
// funcpoint type — the shapes an indirect call receiver
// can carry.
func isFuncTypeRef(t ir.TypeRef) bool {
	if _, ok := t.Payload.(*ir.FuncPayload); ok {
		return true
	}
	if p, ok := t.Payload.(*ir.NamedTypePayload); ok {
		return p.Symbol.Kind == sema.KindFuncPoint
	}
	return false
}

func (b *builder) emitCall(fc *fnCtx, span contract.Span, e *ir.Expr, fromStmt bool) *wire.Msg {
	p, ok := e.Payload.(*ir.CallPayload)
	if !ok {
		b.unsupported(e.Span, "call without payload")
		return nil
	}
	if e.Ref.Validate() && e.Ref.Kind == sema.RefCall {
		if cp, ok2 := e.Ref.Payload.(*sema.CallRefPayload); ok2 && b.isStrippedLogAPI(cp) {
			return nil
		}
	}
	// Args first pass (values), then out-var declarations, so
	// slot allocation order matches declaration order while
	// the wire parameter list keeps source order.
	args := make([]*wire.Msg, len(p.Args))
	for i, a := range p.Args {
		if _, isOutVar := a.Payload.(*ir.OutVarPayload); isOutVar {
			continue
		}
		args[i] = b.emitValueExpr(fc, a)
	}
	for i, a := range p.Args {
		if _, isOutVar := a.Payload.(*ir.OutVarPayload); isOutVar {
			args[i] = b.declareOutVar(fc, a)
		}
	}
	callee := p.Callee
	name := calleeDisplayName(callee)
	callPos := callee.Span
	mp, isMember := callee.Payload.(*ir.MemberPayload)
	if isMember {
		callPos = mp.Object.Span
	}
	cp, hasCallRef := e.Ref.Payload.(*sema.CallRefPayload)
	if e.Ref.Validate() && e.Ref.Kind != sema.RefCall {
		hasCallRef = false
	}
	var op uint64
	var params []*wire.Msg
	isBuiltinOrIndirect := false
	switch {
	case hasCallRef && cp.HasTarget && cp.Target.Module.Origin == sema.OriginBuiltin:
		id, ok := p.APIID.Uint64(), p.HasAPIID
		if !ok {
			b.diag(RuleEmitMissingID, span, "builtin call %s API ID unresolved", name)
			return nil
		}
		op, params = id, args
		isBuiltinOrIndirect = true
		if !isMember {
			callPos = callee.Span
		}
	case hasCallRef && cp.HasTarget && cp.Target.Module.Origin == sema.OriginProject:
		fi, ok := b.graphFuncs[cp.Target.Module.Path][cp.Target.Name]
		if !ok || fi.pos == "" {
			b.diag(RuleEmitMissingID, span, "project call %s decl pos unresolved", name)
			return nil
		}
		if cp.Target.Module.Path == fc.module {
			op = b.opcode(dialect.OpInvokeLocalFunc, span)
			if cp.Mode == sema.CallStart {
				op = b.opcode(dialect.OpInvokeLocalFuncAsync, span)
			}
			params = []*wire.Msg{wire.VarValueString(fi.pos), listVal(args)}
			callPos = callee.Span
		} else {
			op = b.opcode(dialect.OpInvokeGraphFunc, span)
			if cp.Mode == sema.CallStart {
				op = b.opcode(dialect.OpStartGraphFunc, span)
			}
			recv := b.graphCallReceiver(fc, callee)
			params = []*wire.Msg{recv, wire.VarValueString(b.graphID(cp.Target.Module.Path)), wire.VarValueString(fi.pos), listVal(args)}
			callPos = calleeSpan(callee)
		}
	default:
		// Indirect func-value call through a local/field.
		if _, isIdent := callee.Payload.(*ir.IdentPayload); isIdent && callee.HasType {
			if _, isFunc := callee.Type.Payload.(*ir.FuncPayload); isFunc {
				name = funcCallName(callee.Type)
			}
		}
		if ip, ok := callee.Payload.(*ir.IdentPayload); ok {
			_, isField := fc.fields[ip.Name]
			if isField || ip.LocalSlot >= 0 {
				op = b.opcode(dialect.OpInvokeFunctionValue, span)
				if hasCallRef && cp.Mode == sema.CallStart {
					op = b.opcode(dialect.OpStartFunctionValue, span)
				}
				recv := b.emitValueExpr(fc, callee)
				params = []*wire.Msg{recv, listVal(args)}
				isBuiltinOrIndirect = true
				callPos = callee.Span
			}
		}
		// Indirect call through any other func-typed
		// value expression (map/list index, member,
		// parenthesized): stock encodes the callee value
		// as the InvokeFunctionValue receiver exactly
		// like the ident path (probe t9: Invoke Func(...)
		// over a MapGetValue sub-caller).
		if op == 0 && callee.HasType && isFuncTypeRef(callee.Type) {
			op = b.opcode(dialect.OpInvokeFunctionValue, span)
			if hasCallRef && cp.Mode == sema.CallStart {
				op = b.opcode(dialect.OpStartFunctionValue, span)
			}
			name = funcCallName(callee.Type)
			recv := b.emitValueExpr(fc, callee)
			params = []*wire.Msg{recv, listVal(args)}
			isBuiltinOrIndirect = true
			callPos = callee.Span
		}
		if op == 0 {
			b.unsupported(span, "call %s needs target/ID resolution", name)
			return nil
		}
	}
	if isBuiltinOrIndirect && hasCallRef && cp.Mode != sema.CallPlain && span.StartLine != 0 {
		callPos = span // start/wait prefix owns f1
	}
	m := callerMsg(b.posString(callPos), "Invoke "+name, op, params, nil)
	if fromStmt && hasCallRef && !cp.HasResult {
		// Statement-position callers carry the RetSub sentinel
		// unless a result type overrides.
		m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(dialect.RetSub.Uint64()))
	}
	if hasCallRef && cp.HasResult {
		if e.HasType {
			if id, ok := b.returnTypeIDOf(e.Type); ok {
				if id != 0 {
					m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(id))
				}
			} else {
				b.diag(RuleEmitMissingID, span, "call %s result type unresolved", name)
			}
		}
	}
	return m
}

func calleeDisplayName(callee *ir.Expr) string {
	switch p := callee.Payload.(type) {
	case *ir.IdentPayload:
		return p.Name
	case *ir.MemberPayload:
		return p.Name
	}
	return "call"
}

func calleeSpan(callee *ir.Expr) contract.Span {
	if p, ok := callee.Payload.(*ir.MemberPayload); ok {
		return p.NameSpan
	}
	return callee.Span
}

// declareOutVar declares an out-var slot and returns its
// operand (the declaration position string).
func (b *builder) declareOutVar(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p, ok := e.Payload.(*ir.OutVarPayload)
	if !ok {
		return b.emitValueExpr(fc, e)
	}
	// Call-site out-var operands anchor on the NAME token
	// (stock wire sample: ReadIntWithRetry/SetMaterialProperty
	// out-var args) — the opposite anchor from declaration
	// out params, which sit on the out keyword.
	pos := b.posString(p.NameSpan)
	if pos == "" {
		pos = b.posString(e.Span)
	}
	fc.declareChecked(p.Name, p.Slot, p.NameSpan)
	return wire.VarValueString(pos)
}

// graphCallReceiver: postfix hosts evaluate their receiver,
// other member objects evaluate, alias heads read through
// the global entity singleton.
func (b *builder) graphCallReceiver(fc *fnCtx, callee *ir.Expr) *wire.Msg {
	if mp, ok := callee.Payload.(*ir.MemberPayload); ok {
		if gp, ok2 := mp.Object.Payload.(*ir.GenericPostfixPayload); ok2 {
			return b.emitValueExpr(fc, gp.Object)
		}
		if _, isIdent := mp.Object.Payload.(*ir.IdentPayload); !isIdent {
			return b.emitValueExpr(fc, mp.Object)
		}
		if mp.Receiver == nil {
			b.diag(RuleEmitMissingID, calleeSpan(callee), "graph call receiver return ID unresolved")
			return wire.NewMsg(wire.MsgVarValue)
		}
		return funcVal(b.entityCaller(&ir.Expr{
			Span: calleeSpan(callee), HasType: true,
			Type:    ir.TypeRef{IDs: ir.TypeIDs{Return: mp.Receiver.ReturnID, HasReturn: true}},
			Ref:     sema.NewEntityRef(true),
			Payload: &ir.EntityRefPayload{},
		}))
	}
	return funcVal(b.entityCaller(&ir.Expr{
		Span:    calleeSpan(callee),
		Ref:     sema.NewEntityRef(true),
		Payload: &ir.EntityRefPayload{},
	}))
}

// isStrippedLogAPI omits release-build log/assert calls:
// builtin StdLibrary log APIs, only in non-debug compiles
// with an editor generation present. The stock -d debug flag
// keeps them.
func (b *builder) isStrippedLogAPI(cp *sema.CallRefPayload) bool {
	if b.deps.Debug || !b.deps.HasEditor || !cp.HasTarget {
		return false
	}
	if cp.Target.Module.Origin != sema.OriginBuiltin || path.Base(cp.Target.Module.Path) != "StdLibrary.fcc" {
		return false
	}
	switch cp.Target.Name {
	case "LogInfo", "LogWarning", "LogError", "Assert":
		return true
	}
	return false
}
