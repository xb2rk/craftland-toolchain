package emit

import (
	"strconv"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/wire"
)

// emitCall lowers one call ExprCall to its raw FuncCaller (value
// contexts wrap with FuncVal). Classification by RefCall target:
// builtin API -> project graph/local func -> indirect func value.
func (b *builder) emitCall(fc *fnCtx, span contract.Span, e *ir.Expr) *wire.Msg {
	p := e.Payload.(*ir.CallPayload)
	ref := e.Ref
	// Args first pass (non-out), then out-var declarations (V1
	// commitOutputs timing): slot order matches declaration order.
	args := make([]*wire.Msg, len(p.Args))
	for i, a := range p.Args {
		if a.Kind == ir.ExprOutVar {
			continue
		}
		args[i] = b.emitValueExpr(fc, a)
	}
	for i, a := range p.Args {
		if a.Kind == ir.ExprOutVar {
			args[i] = b.declareOutVar(fc, a)
		}
	}
	callee := p.Callee
	name := calleeDisplayName(callee)
	callPos := callee.Span
	isMember := callee.Kind == ir.ExprMember
	if isMember {
		if mp, ok := callee.Payload.(*ir.MemberPayload); ok {
			callPos = mp.Object.Span
		}
	}
	var op uint64
	var params []*wire.Msg
	isBuiltinOrIndirect := false
	hasTarget := e.HasRef && ref.Kind == sema.RefCall && ref.HasTarget
	target := ref.Target
	switch {
	case hasTarget && target.Kind == sema.KindFunc && target.Tier != sema.TierProject:
		id, ok := b.apiID(target.Module, target.Name)
		if !ok {
			b.unsupported(span, "unsupported emit call %s (unresolved API ID)", name)
			return nil
		}
		op, params = id, args
		isBuiltinOrIndirect = true
		if !isMember {
			callPos = callee.Span
		}
	case hasTarget && target.Kind == sema.KindFunc && target.Tier == sema.TierProject:
		declPos := posString(ref.TargetSpan)
		if declPos == "" {
			b.unsupported(span, "unsupported emit call %s (unresolved func decl pos)", name)
			return nil
		}
		if target.Module == fc.module {
			op = b.opcode(dialect.OpInvokeLocalFunc)
			if ref.Mode == sema.RefCallStart {
				op = b.opcode(dialect.OpInvokeLocalFuncAsync)
			}
			params = []*wire.Msg{wire.VarValueString(declPos), wire.ListVal(args)}
			callPos = callee.Span
		} else {
			op = b.opcode(dialect.OpInvokeGraphFunc)
			if ref.Mode == sema.RefCallStart {
				op = b.opcode(dialect.OpStartGraphFunc)
			}
			recv := b.graphCallReceiver(fc, callee)
			params = []*wire.Msg{recv, wire.VarValueString(b.graphID(target.Module)), wire.VarValueString(declPos), wire.ListVal(args)}
			callPos = calleeSpan(callee)
		}
	default:
		// Indirect func-value call through a local/field identifier.
		if callee.Kind == ir.ExprIdent {
			if ip, ok := callee.Payload.(*ir.IdentPayload); ok {
				_, isLocal := fc.lookup(ip.Name)
				_, isField := fc.fields[ip.Name]
				if isLocal || isField {
					op = b.opcode(dialect.OpInvokeFunctionValue)
					if ref.Mode == sema.RefCallStart {
						op = b.opcode(dialect.OpStartFunctionValue)
					}
					recv := b.emitValueExpr(fc, callee)
					params = []*wire.Msg{recv, wire.ListVal(args)}
					isBuiltinOrIndirect = true
					callPos = callee.Span
				}
			}
		}
		if op == 0 {
			b.unsupported(span, "unsupported emit call %s (needs target/ID/role resolution)", name)
			return nil
		}
	}
	if isBuiltinOrIndirect && e.HasRef && ref.Mode != sema.RefCallPlain && span.StartLine != 0 {
		callPos = span // start/wait prefix owns f1
	}
	m := stmtCaller(callPos, "Invoke "+name, op, params, nil)
	if e.HasRef && ref.Kind == sema.RefCall && ref.HasResult {
		rt := ir.TypeRefFromInfo(ref.Result)
		if id, ok := b.storageTypeIDOK(rt); ok {
			if id != 0 {
				m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
			}
		} else {
			b.unsupported(span, "unsupported emit call %s result type (unresolved storage type ID)", name)
		}
	}
	return m
}

func calleeDisplayName(callee *ir.Expr) string {
	switch callee.Kind {
	case ir.ExprIdent:
		if p, ok := callee.Payload.(*ir.IdentPayload); ok {
			return p.Name
		}
	case ir.ExprMember:
		if p, ok := callee.Payload.(*ir.MemberPayload); ok {
			return p.Name
		}
	}
	return "call"
}

func calleeSpan(callee *ir.Expr) contract.Span {
	if callee.Kind == ir.ExprMember {
		if p, ok := callee.Payload.(*ir.MemberPayload); ok {
			return p.NameSpan
		}
	}
	return callee.Span
}

// declareOutVar declares an out-var slot and returns its operand.
func (b *builder) declareOutVar(fc *fnCtx, e *ir.Expr) *wire.Msg {
	p, ok := e.Payload.(*ir.OutVarPayload)
	if !ok {
		return b.emitValueExpr(fc, e)
	}
	pos := posString(p.NameSpan)
	if pos == "" {
		pos = posString(e.Span)
	}
	fc.declare(p.Name, pos, e.Type)
	return wire.VarValueString(pos)
}

// graphCallReceiver evaluates the receiver for a cross-graph call:
// postfix host when present, other member objects evaluated, else
// the GlobalEntity runtime caller.
func (b *builder) graphCallReceiver(fc *fnCtx, callee *ir.Expr) *wire.Msg {
	if mp, ok := callee.Payload.(*ir.MemberPayload); ok {
		if gp, ok2 := mp.Object.Payload.(*ir.GenericPostfixPayload); ok2 {
			return b.emitValueExpr(fc, gp.Object)
		}
		if mp.Object.Kind != ir.ExprIdent {
			return b.emitValueExpr(fc, mp.Object)
		}
	}
	return wire.FuncVal(stmtCaller(callee.Span, "Invoke GlobalEntity", b.opcode(dialect.OpGlobalEntity), nil, nil))
}

// typeLiteralID resolves a typeof type to its wire ID (V1
// ResolveTypeLiteral): named via tables, collections interned
// structurally (erased all-object families use 1/216), entity types
// interned by owner, unresolved yields the RetVoid sentinel.
func (b *builder) typeLiteralID(t ir.TypeRef) uint64 {
	fam := t.Family
	if fam == ast.FamilyNone {
		switch carrierOf(t) {
		case dialect.BuiltinList:
			fam = ast.FamilyList
		case dialect.BuiltinMap:
			fam = ast.FamilyMap
		case dialect.BuiltinEntity:
			fam = ast.FamilyEntity
		}
	}
	if fam == ast.FamilyList || fam == ast.FamilyMap {
		var argTypes []ir.TypeRef
		if fam == ast.FamilyMap {
			argTypes = t.Args
		} else if len(t.Args) > 0 {
			argTypes = t.Args[:1]
		}
		var parts []uint64
		var names []string
		allObjects := true
		for _, at := range argTypes {
			pid, pname := b.boundTypeArgument(at)
			parts = append(parts, pid)
			names = append(names, pname)
			if pid != 0 {
				allObjects = false
			}
		}
		if fam == ast.FamilyMap && len(argTypes) == 0 {
			allObjects = true
		}
		if allObjects {
			if fam == ast.FamilyList {
				return 1
			}
			return 216
		}
		key := fam.String() + jsonStringList(names)
		if b.alloc != nil {
			return b.alloc.InternType(key, fam.String(), parts)
		}
		return 0
	}
	if fam == ast.FamilyEntity {
		owner := ""
		if len(t.Args) > 0 {
			owner = typeNameOf(t.Args[0])
		}
		key := "runtime:entity:Unresolved:" + owner
		if b.alloc != nil {
			return b.alloc.InternType(key, "entity", nil)
		}
		return 0
	}
	if id, ok := b.typeIDOfOK(t); ok {
		return id
	}
	return retVoid
}

func (b *builder) boundTypeArgument(t ir.TypeRef) (uint64, string) {
	name := typeNameOf(t)
	if id, ok := b.typeIDOfOK(t); ok {
		return id, name
	}
	id := b.typeLiteralID(t)
	if id == retVoid && b.alloc != nil {
		id = b.alloc.InternType("Unresolved:"+name, "unresolved", nil)
	}
	return id, name
}

func jsonStringList(names []string) string {
	var sb strings.Builder
	sb.WriteByte('[')
	for i, n := range names {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(strconv.Quote(n))
	}
	sb.WriteByte(']')
	return sb.String()
}
