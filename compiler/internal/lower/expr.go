package lower

import (
	"strconv"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
)

// refRequiredKinds are the IR expression kinds whose checker
// verdict must carry a Ref. Every other kind is structural:
// it carries Type only, and a Ref on it is a checker bug.
var refRequiredKinds = map[ir.ExprKind]bool{
	ir.ExprIdent:     true,
	ir.ExprMember:    true,
	ir.ExprCall:      true,
	ir.ExprEntityRef: true,
}

// expr lowers one expression, copying its checker verdict.
// Parentheses are transparent (the inner verdict rides the
// inner node, as in V3 lower).
func (l *lowerer) expr(e ast.Expr) *ir.Expr {
	if e == nil {
		return nil
	}
	if p, ok := e.(*ast.ParenExpr); ok {
		return l.expr(p.Value)
	}
	rv, hasEntry := l.res.ByNode[e]
	if !hasEntry {
		l.diag(RuleLowerMissingEntry, e.Span(), "no checked verdict for %T", e)
	}
	out := &ir.Expr{Span: e.Span()}
	switch v := e.(type) {
	case *ast.LiteralExpr:
		out.Kind = ir.ExprLiteral
		out.Payload = &ir.LiteralPayload{Text: v.Text, Value: v.Value}
	case *ast.IdentExpr:
		out.Kind = ir.ExprIdent
		slot := -1
		if l.frame != nil && rv.HasRef && rv.Ref.Kind == sema.RefLocal {
			s, ok := l.frame.lookup(v.Name)
			if !ok {
				l.diag(RuleLowerFrameMismatch, v.Span(), "local %q has no frame slot", v.Name)
			} else {
				slot = s
			}
		} else if l.frame != nil {
			if s, ok := l.frame.lookup(v.Name); ok {
				slot = s
			}
		}
		out.Payload = &ir.IdentPayload{Name: v.Name, LocalSlot: slot}
	case *ast.EntityRefExpr:
		out.Kind = ir.ExprEntityRef
	case *ast.MemberExpr:
		out.Kind = ir.ExprMember
		mp := &ir.MemberPayload{
			Object: l.expr(v.Object), Name: v.Name,
			NameSpan: v.NameSpan, DotSpan: v.DotSpan,
		}
		l.stampMember(mp, rv)
		out.Payload = mp
	case *ast.CallExpr:
		return l.callExpr(e, v.Callee, v.Args)
	case *ast.OutVarArgExpr:
		out.Kind = ir.ExprOutVar
		slot := -1
		if l.frame != nil {
			slot = l.frame.declare(v.Name)
		} else {
			l.diag(RuleLowerFrameMismatch, v.Span(), "out var outside a frame")
		}
		out.Payload = &ir.OutVarPayload{Name: v.Name, NameSpan: v.NameSpan, Slot: slot}
	case *ast.UnaryExpr:
		out.Kind = ir.ExprUnary
		out.Payload = &ir.UnaryPayload{Op: mapUnaryOp(v.Op), Value: l.expr(v.Value)}
	case *ast.BinaryExpr:
		out.Kind = ir.ExprBinary
		out.Payload = &ir.BinaryPayload{Op: mapBinaryOp(v.Op), Left: l.expr(v.Left), Right: l.expr(v.Right), OpSpan: v.OpSpan}
	case *ast.CastExpr:
		out.Kind = ir.ExprCast
		p := &ir.CastPayload{Value: l.expr(v.Value), Target: l.convertBySpan(v.Type)}
		if rv, ok := l.res.ByNode[v]; ok && rv.HasLitCast {
			p.LitAction, p.HasLitAction = rv.LitCast, true
		}
		out.Payload = p
	case *ast.TypeofExpr:
		out.Kind = ir.ExprTypeof
		out.Payload = &ir.TypeofPayload{Target: l.convertBySpanSoft(v.Type)}
	case *ast.IdentLiteralExpr:
		out.Kind = ir.ExprIdentLiteral
		out.Payload = &ir.IdentLiteralPayload{Type: l.convertBySpan(v.Type), Name: v.Name}
	case *ast.GenericPostfixExpr:
		out.Kind = ir.ExprGenericPostfix
		p := &ir.GenericPostfixPayload{Object: l.expr(v.Object)}
		for _, a := range v.Args {
			p.Args = append(p.Args, l.convertBySpan(a))
		}
		out.Payload = p
	case *ast.IndexExpr:
		out.Kind = ir.ExprIndex
		out.Payload = &ir.IndexPayload{Object: l.expr(v.Object), Index: l.expr(v.Index), BracketSpan: v.BracketSpan}
	case *ast.ListLitExpr:
		// The parser speculatively parses bare {} as an empty
		// list (it has no expected-type context); when the
		// checked verdict type is a map, reclassify to the
		// empty map literal — stock encodes IsMap there, and
		// an IsList value in a map field reads back as a nil
		// map at runtime (V1 localDefault type-directed path).
		if len(v.Elems) == 0 && v.Type == nil && rv.HasType && isMapTypeHandle(rv.Type) {
			out.Kind = ir.ExprMapLit
			et := l.convertType(rv.Type, e.Span())
			out.Payload = &ir.MapPayload{ElemType: &et}
		} else {
			out.Kind = ir.ExprListLit
			p := &ir.ListPayload{ElemType: l.convertBySpanPtr(v.Type)}
			for _, el := range v.Elems {
				p.Elems = append(p.Elems, l.expr(el))
			}
			out.Payload = p
		}
	case *ast.MapLitExpr:
		out.Kind = ir.ExprMapLit
		p := &ir.MapPayload{ElemType: l.convertBySpanPtr(v.Type)}
		for _, it := range v.Items {
			p.Items = append(p.Items, ir.MapItemIR{Key: l.expr(it.Key), Value: l.expr(it.Value), Span: it.Span_})
		}
		out.Payload = p
	case *ast.TupleLitExpr:
		out.Kind = ir.ExprTupleLit
		p := &ir.TuplePayload{Qualifier: v.Qualifier, Name: v.Name}
		for _, f := range v.Fields {
			p.Fields = append(p.Fields, ir.NamedFieldIR{Name: f.Name, Value: l.expr(f.Value), Span: f.Span_})
		}
		out.Payload = p
	case *ast.VectorLitExpr:
		out.Kind = ir.ExprVectorLit
		carrier := dialect.BuiltinUnknown
		if rv.HasType {
			if car, ok := l.reg.ScalarCarrier(rv.Type); ok {
				carrier = car
			}
		}
		if carrier == dialect.BuiltinUnknown {
			if row, ok := dialect.CarrierByName(v.Head); ok {
				carrier = row.Type
			}
		}
		p := &ir.VectorPayload{Head: v.Head, Carrier: carrier}
		for _, el := range v.Elems {
			p.Elems = append(p.Elems, l.expr(el))
		}
		out.Payload = p
	case *ast.LocStringLitExpr:
		out.Kind = ir.ExprLocString
		p := &ir.LocStringPayload{Text: l.expr(v.Text)}
		if v.Args != nil {
			p.Args = l.expr(v.Args)
		}
		out.Payload = p
	case *ast.AnonFuncExpr:
		out.Kind = ir.ExprAnonFunc
		out.Payload = &ir.AnonFuncPayload{Func: l.anonFunc(v)}
	default:
		l.diag(RuleLowerUnsupported, e.Span(), "unsupported expression %T", e)
		out.Kind = ir.ExprLiteral
		out.Payload = &ir.LiteralPayload{}
	}
	l.finishExpr(out, e, rv, hasEntry)
	return out
}

// stampMember fills the D3 identity stamps of a lowered member
// from its checker verdict: bound property ID, editor graph
// registration IDs, and the global-entity receiver return ID
// for alias-head graph fields (the exact shape emit's
// graphFieldReceiver synthesizes a receiver for).
func (l *lowerer) stampMember(mp *ir.MemberPayload, rv sema.Resolved) {
	if !rv.HasRef {
		return
	}
	switch pl := rv.Ref.Payload.(type) {
	case *sema.PropertyRefPayload:
		if pid, ownerID, ok := l.reg.PropBinding(pl.Owner, pl.Member); ok {
			mp.Prop = &ir.PropStamp{ID: pid, OwnerID: ownerID}
		}
	case *sema.GraphFieldRefPayload:
		if pl.Editor {
			if ef, _, ok := l.reg.EditorGraphFieldByTarget(pl.Target, pl.Field); ok {
				mp.Editor = &ir.EditorStamp{GraphID: ef.GraphID, FieldID: ef.FieldID}
			}
		}
	}
	// Alias-head receivers: emit synthesizes a global-entity
	// receiver for every ident-headed member in graph
	// field/call position, whatever the ref payload kind
	// (callee members carry FuncValueRef, not GraphFieldRef),
	// so the stamp follows the same shape condition.
	if mp.Object != nil && mp.Object.Kind == ir.ExprIdent {
		if id, ok := l.reg.ReceiverReturnID(true); ok {
			mp.Receiver = &ir.ReceiverStamp{ReturnID: id}
		}
	}
}

// finishExpr applies the fail-closed verdict rules shared by
// every non-call expression: required kinds must carry a valid
// Ref, structural kinds must not, and types must be present
// (nil literal and void calls excepted).
func (l *lowerer) finishExpr(out *ir.Expr, e ast.Expr, rv sema.Resolved, hasEntry bool) {
	// D3 stamp: event-value identity (allocated, joined wire,
	// bare-name mirror fallback — the order emit's old
	// eventIDForSymbol used), so emit never re-resolves events.
	if rv.HasRef && rv.Ref.Kind == sema.RefEventValue {
		if pl, ok := rv.Ref.Payload.(*sema.EventValueRefPayload); ok {
			if v, ok2 := l.numericFor(pl.Target); ok2 {
				out.EventID, out.HasEventID = v, true
			} else if v, ok2 := l.reg.WireID(pl.Target); ok2 {
				out.EventID, out.HasEventID = v, true
			} else if v, ok2 := l.reg.EventIDByName(pl.Target.Name); ok2 {
				out.EventID, out.HasEventID = v, true
			}
		}
	}
	if hasEntry {
		// Head identifiers (enum/type heads of a member, and
		// module-alias heads of qualified calls like
		// List.Contain) carry no value Ref by checker design —
		// possibly not even a type. A frame hit would make it a
		// genuine missing local Ref instead.
		isHead := false
		if id, ok := e.(*ast.IdentExpr); ok && !rv.HasRef {
			if l.frame == nil {
				isHead = true
			} else if _, hit := l.frame.lookup(id.Name); !hit {
				isHead = true
			}
		}
		if refRequiredKinds[out.Kind] {
			if !rv.HasRef || !rv.Ref.Validate() {
				if !isHead {
					l.diag(RuleLowerMissingRef, e.Span(), "expression %T requires a Ref", e)
				}
			} else {
				out.Ref = rv.Ref
			}
		} else if rv.HasRef {
			// IdentLiteral may carry an enum Ref; everything
			// else structural must not.
			if out.Kind == ir.ExprIdentLiteral && rv.Ref.Validate() {
				out.Ref = rv.Ref
			} else {
				l.diag(RuleLowerUnexpectedRef, e.Span(), "structural expression %T carries a Ref", e)
			}
		}
		if rv.HasType {
			out.Type = l.convertType(rv.Type, e.Span())
			out.HasType = true
			// Entity singleton receivers override the return
			// projection with their per-kind receiver ID
			// (sema ReceiverReturnID); semantically both
			// kinds remain the bare entity generic.
			if out.Kind == ir.ExprEntityRef && rv.Ref.Validate() {
				if pl, ok := rv.Ref.Payload.(*sema.EntityRefPayload); ok {
					if id, ok := l.reg.ReceiverReturnID(pl.Global); ok {
						out.Type.IDs.Return = id
						out.Type.IDs.HasReturn = true
					}
				}
			}
		} else if !isHead && !l.typeOptional(out, e, rv) {
			l.diag(RuleLowerMissingType, e.Span(), "expression %T has no checked type", e)
		}
	}
}

func (l *lowerer) typeOptional(out *ir.Expr, e ast.Node, rv sema.Resolved) bool {
	if lit, ok := e.(*ast.LiteralExpr); ok && lit.Kind == ast.LitNil {
		return true
	}
	if out.Kind == ir.ExprCall && rv.HasRef {
		if p, ok := rv.Ref.Payload.(*sema.CallRefPayload); ok && !p.HasResult {
			return true
		}
	}
	return false
}

// callExpr lowers a call (expression or statement form; node
// carries the verdict). Default arguments pad from the winning
// declaration's AST signature — param count and default
// literals are mechanical facts of that declaration.
func (l *lowerer) callExpr(node ast.Node, callee ast.Expr, args []ast.Expr) *ir.Expr {
	out := &ir.Expr{Kind: ir.ExprCall, Span: node.Span()}
	rv, hasEntry := l.res.ByNode[node]
	if !hasEntry {
		l.diag(RuleLowerMissingEntry, node.Span(), "no checked verdict for call")
	}
	p := &ir.CallPayload{Callee: l.expr(callee)}
	for _, a := range args {
		p.Args = append(p.Args, l.expr(a))
	}
	if hasEntry && rv.HasRef {
		if rv.Ref.Validate() {
			out.Ref = rv.Ref
		} else {
			l.diag(RuleLowerMissingRef, node.Span(), "call Ref does not validate")
		}
	} else if hasEntry {
		l.diag(RuleLowerMissingRef, node.Span(), "call requires a RefCall")
	}
	if hasEntry && rv.HasType {
		out.Type = l.convertType(rv.Type, node.Span())
		out.HasType = true
	} else if hasEntry && !l.typeOptional(out, node, rv) {
		l.diag(RuleLowerMissingType, node.Span(), "call has no checked type")
	}
	// Pad omitted trailing defaults (stock callers always
	// carry the full parameter list). Verdicts for builtin/
	// editor header defaults are recorded by the checker
	// (recordUnwalkedSignatures); lower only copies them.
	if rv.HasRef && rv.Ref.Kind == sema.RefCall {
		if cp, ok := rv.Ref.Payload.(*sema.CallRefPayload); ok && cp.HasTarget {
			// D3 stamp: builtin call targets carry their joined
			// stock API ID on the payload; emit never re-resolves.
			if cp.Target.Origin == sema.OriginBuiltin {
				if id, ok3 := l.reg.APIID(cp.Target.Module, cp.Target.Name); ok3 {
					p.APIID, p.HasAPIID = id, true
				}
			}
			if sig, ok2 := l.declSignature(cp.Target); ok2 {
				for len(p.Args) < len(sig.Params) {
					prm := sig.Params[len(p.Args)]
					if prm.Out || prm.Default == nil {
						break
					}
					def := l.expr(prm.Default)
					if def != nil && !def.HasType {
						def.Type = l.convertBySpan(prm.Type)
						def.HasType = true
					}
					p.Args = append(p.Args, def)
				}
			}
		}
	}
	out.Payload = p
	return out
}

// declSignature returns the AST signature of a declaration
// identity (for default padding).
func (l *lowerer) declSignature(id sema.SymbolID) (ast.Signature, bool) {
	switch d := l.bySymbol[id].(type) {
	case *ast.FuncDecl:
		return d.Sig, true
	case *ast.FuncHeaderDecl:
		return d.Sig, true
	case *ast.DeclareFuncDecl:
		return d.Sig, true
	case *ast.DefineFuncPointDecl:
		return d.Sig, true
	}
	return ast.Signature{}, false
}

func (l *lowerer) anonFunc(v *ast.AnonFuncExpr) *ir.Func {
	rs := l.sigOf(v, v.Sig, v.Async)
	saved := l.frame
	paramBase := 0
	hasParamBase := saved != nil
	if saved != nil {
		paramBase = saved.next + saved.pendingTotal()
		l.frame = newChildFrame(saved, paramBase)
	} else {
		l.frame = newFrame()
	}
	params := l.paramsFromSig(rs, v.Sig)
	for i, ap := range v.Sig.Params {
		if ap.Default != nil && i < len(params) {
			params[i].Default = l.expr(ap.Default)
		}
	}
	out := &ir.Func{Async: v.Async, Params: params, Result: l.resultFromSig(rs, v.Sig, v.Span_), Span: v.Span_,
		ParamBase: paramBase, HasParamBase: hasParamBase}
	if v.Body != nil {
		out.Body = l.block(v.Body)
	}
	l.frame = saved
	return out
}

func mapUnaryOp(op ast.UnaryOp) ir.UnaryOp {
	switch op {
	case ast.OpPos:
		return ir.OpPos
	case ast.OpNeg:
		return ir.OpNeg
	case ast.OpNot:
		return ir.OpNot
	case ast.OpBitNot:
		return ir.OpBitNot
	}
	return ir.OpPos
}

func mapBinaryOp(op ast.BinaryOp) ir.BinaryOp {
	switch op {
	case ast.OpAdd:
		return ir.OpAdd
	case ast.OpSub:
		return ir.OpSub
	case ast.OpMul:
		return ir.OpMul
	case ast.OpDiv:
		return ir.OpDiv
	case ast.OpMod:
		return ir.OpMod
	case ast.OpEq:
		return ir.OpEq
	case ast.OpNeq:
		return ir.OpNeq
	case ast.OpLt:
		return ir.OpLt
	case ast.OpLte:
		return ir.OpLte
	case ast.OpGt:
		return ir.OpGt
	case ast.OpGte:
		return ir.OpGte
	case ast.OpAnd:
		return ir.OpAnd
	case ast.OpOr:
		return ir.OpOr
	case ast.OpBitAnd:
		return ir.OpBitAnd
	case ast.OpBitOr:
		return ir.OpBitOr
	case ast.OpBitXor:
		return ir.OpBitXor
	case ast.OpShl:
		return ir.OpShl
	case ast.OpShr:
		return ir.OpShr
	}
	return ir.OpAdd
}

// synthStepExpr builds the literal step expression for a
// two-operand for-index clause from the checker's StepDelta.
// The value is typed directly (the sign lives in I64); Text
// keeps the historical magnitude spelling for diagnostics.
func synthStepExpr(delta int64, span contract.Span) *ir.Expr {
	text := strconv.FormatInt(delta, 10)
	if delta < 0 {
		text = text[1:]
	}
	return &ir.Expr{
		Kind: ir.ExprLiteral, Span: span,
		Type:    ir.TypeRef{Class: ir.TypeScalar, Carrier: dialect.BuiltinInt, Scalar: dialect.ScalarInt},
		HasType: true,
		Payload: &ir.LiteralPayload{
			Text:  text,
			Value: dialect.IntLiteralOf(delta),
		},
	}
}
