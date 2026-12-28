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
// isStrippedLogAPI reports whether a call target is a stock log
// API elided in release mode (stock fccompile without -d; verified
// against seed S013 and LethalRun Logger). Debug mode keeps them.
func (b *builder) isStrippedLogAPI(ref sema.Ref) bool {
	if b.gen != nil && b.gen.Features().Debug {
		return false
	}
	if !ref.HasTarget || ref.Target.Kind != sema.KindFunc {
		return false
	}
	if ref.Target.Module != "StdLibrary.fcc" {
		return false
	}
	switch ref.Target.Name {
	case "LogInfo", "LogWarning", "LogError":
		return true
	}
	return false
}

func (b *builder) emitCall(fc *fnCtx, span contract.Span, e *ir.Expr, fromStmt bool) *wire.Msg {
	p := e.Payload.(*ir.CallPayload)
	ref := e.Ref
	if b.isStrippedLogAPI(ref) {
		return nil
	}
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
		// Member builtin calls keep the qualifier span (callPos preset).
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
			params = []*wire.Msg{recv, wire.VarValueString(b.graphIDFor(target.Module, target.Owner)), wire.VarValueString(declPos), wire.ListVal(args)}
			callPos = calleeSpan(callee)
		}
	default:
		// Indirect func-value call through a local/field identifier.
		// Stock names these callers by signature:
		// "Invoke Func(<param types>)<result>" (V1 functionSignature).
		if callee.Kind == ir.ExprIdent && callee.HasType && callee.Type.Func != nil {
			name = funcCallName(callee.Type.Func)
		} else if callee.Kind == ir.ExprIdent && e.HasRef && e.Ref.Sig != nil {
			name = funcCallName(&ast.FuncTypeRef{Sig: *e.Ref.Sig})
		}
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
	if fromStmt && !(e.HasRef && ref.Kind == sema.RefCall && ref.HasResult) {
		// Statement-position callers carry the RetSub sentinel
		// unless a result type overrides it below.
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(retSub)
	}
	if e.HasRef && ref.Kind == sema.RefCall {
		if id, ok := b.callResultID(ref, callee); ok {
			if id != 0 {
				m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
			}
		} else if ref.HasResult {
			b.unsupported(span, "unsupported emit call %s result type (unresolved storage type ID)", name)
		}
	}
	return m
}

// callResultID resolves a call's ReturnType ID: from the sema Ref
// result when recorded, else from the target symbol's signature in
// the index (builtin header sigs sema resolved without recording a
// result, e.g. Math.Exponentiation -> Number).
func (b *builder) callResultID(ref sema.Ref, callee *ir.Expr) (uint64, bool) {
	var rt ir.TypeRef
	switch {
	case ref.HasResult:
		rt = ir.TypeRefFromInfo(ref.Result)
	case ref.HasTarget && b.ix != nil:
		sym, ok := b.ix.Lookup(ref.Target)
		if !ok || sym == nil || sym.Sig == nil || sym.Sig.Result == nil {
			return 0, false
		}
		rt = ir.TypeRefFromInfo(b.ix.Classify(sym.FileID, *sym.Sig.Result))
	case callee.HasType && callee.Type.Func != nil && callee.Type.Func.Sig.Result != nil && b.ix != nil:
		// Indirect func-value call: result from the recorded callee
		// func signature, classified in the callee's file.
		fid, ok := b.ix.ProjectFileID(callee.Span.Path)
		if !ok {
			return 0, false
		}
		rt = ir.TypeRefFromInfo(b.ix.Classify(fid, *callee.Type.Func.Sig.Result))
	case ref.Sig != nil && ref.Sig.Result != nil && b.ix != nil:
		fid, ok := b.ix.ProjectFileID(callee.Span.Path)
		if !ok {
			return 0, false
		}
		rt = ir.TypeRefFromInfo(b.ix.Classify(fid, *ref.Sig.Result))
	default:
		return 0, false
	}
	return b.returnTypeIDOf(rt)
}

// funcCallName renders the stock caller name for an indirect
// func-value call: Func(<param type spellings>)<result spelling>,
// with an "async " prefix for async signatures.
func funcCallName(f *ast.FuncTypeRef) string {
	params := make([]string, 0, len(f.Sig.Params))
	for _, p := range f.Sig.Params {
		params = append(params, domainSpelling(p.Type))
	}
	name := "Func(" + strings.Join(params, ",") + ")"
	if f.Sig.Result != nil {
		name += domainSpelling(*f.Sig.Result)
	}
	if f.Async {
		name = "async " + name
	}
	return name
}

// domainSpelling renders a DomainType as written (qualifier.name,
// generic args, nested func signatures).
func domainSpelling(dt ast.DomainType) string {
	tr := dt.Type
	base := ""
	switch {
	case tr.Kind == ast.TypeGeneric:
		fam := tr.Family.String()
		if fam == "" {
			fam = tr.Name
		}
		args := make([]string, 0, len(tr.Args))
		for _, a := range tr.Args {
			args = append(args, domainSpelling(a))
		}
		base = fam + "<" + strings.Join(args, ",") + ">"
	case tr.Func != nil:
		base = funcCallName(tr.Func)
	default:
		base = tr.Name
	}
	if dt.Qualifier != "" {
		return dt.Qualifier + "." + base
	}
	return base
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
// the GetGlobalEntity builtin caller (stock shape, with the
// interned entity<Global> return type), falling back to the
// GlobalEntity opcode when the API is unavailable.
func (b *builder) graphCallReceiver(fc *fnCtx, callee *ir.Expr) *wire.Msg {
	if mp, ok := callee.Payload.(*ir.MemberPayload); ok {
		if gp, ok2 := mp.Object.Payload.(*ir.GenericPostfixPayload); ok2 {
			return b.emitValueExpr(fc, gp.Object)
		}
		if mp.Object.Kind != ir.ExprIdent {
			return b.emitValueExpr(fc, mp.Object)
		}
	}
	pos := calleeSpan(callee)
	if id, ok := b.apiID("", "GetGlobalEntity"); ok {
		m := stmtCaller(pos, "Invoke GetGlobalEntity", id, nil, nil)
		gt := ir.TypeRef{Class: sema.ClassGeneric, Family: ast.FamilyEntity, Args: []ir.TypeRef{{Name: "Global"}}}
		if tid := b.typeLiteralID(gt); tid != 0 && tid != retVoid {
			m.V[wire.FuncCallerFieldReturnType] = wire.V64(tid)
		}
		return wire.FuncVal(m)
	}
	m := stmtCaller(pos, "Invoke GetGlobalEntity", b.opcode(dialect.OpGlobalEntity), nil, nil)
	if id, ok := b.mirrorTypeID("entity"); ok {
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
	}
	return wire.FuncVal(m)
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
		if id, ok := b.returnEntityID(t); ok {
			return id
		}
		return 0
	}
	if t.Class == sema.ClassFunc || t.Func != nil {
		if id, ok := b.internFuncType(t); ok {
			return id
		}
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
