package lower

import (
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
)

// block lowers a braced block in a fresh child scope.
func (l *lowerer) block(b *ast.BlockStmt) *ir.Block {
	if b == nil {
		return &ir.Block{}
	}
	l.frame.push()
	out := l.blockContents(b)
	l.frame.pop()
	return out
}

// blockContents lowers statements into the current scope
// (caller owns push/pop — for bodies whose binders were just
// declared into the pushed scope).
func (l *lowerer) blockContents(b *ast.BlockStmt) *ir.Block {
	out := &ir.Block{Span: b.Span_}
	for _, s := range b.Stmts {
		if st := l.stmt(s); st != nil {
			out.Stmts = append(out.Stmts, st)
		}
	}
	return out
}

func (l *lowerer) stmtList(stmts []ast.Stmt) *ir.Block {
	l.frame.push()
	out := &ir.Block{}
	for _, s := range stmts {
		if st := l.stmt(s); st != nil {
			out.Stmts = append(out.Stmts, st)
		}
	}
	l.frame.pop()
	return out
}

func (l *lowerer) stmt(s ast.Stmt) *ir.Stmt {
	if s == nil {
		return nil
	}
	if _, ok := l.res.ByNode[s]; !ok {
		l.diag(RuleLowerMissingEntry, s.Span(), "no checked verdict for statement %T", s)
	}
	mk := func(kind ir.StmtKind, payload ir.StmtPayload) *ir.Stmt {
		return &ir.Stmt{Kind: kind, Span: s.Span(), Payload: payload}
	}
	switch v := s.(type) {
	case *ast.BlockStmt:
		return mk(ir.StmtBlock, &ir.BlockPayload{Block: l.block(v)})
	case *ast.ExprStmt:
		return mk(ir.StmtExpr, &ir.ExprStmtPayload{Expr: l.expr(v.Expr)})
	case *ast.CallStmt:
		return mk(ir.StmtCall, &ir.CallStmtPayload{Call: l.callExpr(s, v.Callee, v.Args)})
	case *ast.VarDeclStmt:
		return l.varDecl(v)
	case *ast.AssignStmt:
		target := l.expr(v.Target)
		if v.Op != ast.AssignOpEq {
			l.allocateModifyTemps(target)
		}
		return mk(ir.StmtAssign, &ir.AssignPayload{Op: mapAssignOp(v.Op), Target: target, Value: l.expr(v.Value)})
	case *ast.FuncPointAssignStmt:
		return mk(ir.StmtFuncPointAssign, &ir.FuncPointAssignPayload{Target: l.expr(v.Target), Value: l.expr(v.Value)})
	case *ast.SelfModifyStmt:
		target := l.expr(v.Target)
		l.allocateModifyTemps(target)
		return mk(ir.StmtSelfModify, &ir.SelfModifyPayload{Target: target, Inc: v.Inc})
	case *ast.ReturnStmt:
		var val *ir.Expr
		if v.Value != nil {
			val = l.expr(v.Value)
		}
		return mk(ir.StmtReturn, &ir.ReturnPayload{Value: val})
	case *ast.IfStmt:
		p := &ir.IfPayload{Cond: l.expr(v.Cond), Then: l.block(v.Then), ElseSpan: v.ElseSpan, CondSpan: v.Cond.Span()}
		if v.Else != nil {
			if eb, ok := v.Else.(*ast.BlockStmt); ok {
				p.Else = &ir.Stmt{Kind: ir.StmtBlock, Span: eb.Span_, Payload: &ir.BlockPayload{Block: l.block(eb)}}
			} else {
				p.Else = l.stmt(v.Else)
			}
		}
		return mk(ir.StmtIf, p)
	case *ast.WhileStmt:
		return mk(ir.StmtWhile, &ir.WhilePayload{Cond: l.expr(v.Cond), Body: l.block(v.Body)})
	case *ast.ForStmt:
		return l.forStmt(v, mk)
	case *ast.SwitchStmt:
		// Allocate the capture slot BEFORE lowering the
		// subject: emit declares $switch before emitting
		// the subject value, so an out-var declared by the
		// subject call must receive the following slot
		// (probe 2026-12-30: switch G(out var x)).
		p := &ir.SwitchPayload{SubjectSlot: -1}
		if l.frame != nil {
			p.SubjectSlot = l.frame.declare("$switch")
		} else {
			l.diag(RuleLowerFrameMismatch, v.Span(), "switch outside a frame")
		}
		p.Subject = l.expr(v.Subject)
		for _, c := range v.Clauses {
			cl := ir.SwitchClauseIR{Span: c.Span_, IsDefault: c.IsDefault()}
			if c.Value != nil {
				cl.Value = l.expr(c.Value)
			}
			cl.Body = l.stmtList(c.Body)
			p.Clauses = append(p.Clauses, cl)
		}
		return mk(ir.StmtSwitch, p)
	case *ast.BreakStmt:
		return mk(ir.StmtBreak, nil)
	case *ast.ContinueStmt:
		return mk(ir.StmtContinue, nil)
	default:
		l.diag(RuleLowerUnsupported, s.Span(), "unsupported statement %T", s)
		return mk(ir.StmtExpr, &ir.ExprStmtPayload{})
	}
}

// allocateModifyTemps reserves frame slots for the $modify
// capture temporaries of a compound indexed/tuple assignment,
// mirroring V1 bindIndexedUpdate: address operands lower (and
// commit their out-vars) first, captures allocate next, then
// the value lowers. The checker's TempCapture fact uses the
// same syntactic shape rule; slot allocation itself is the
// shape-driven mirror emit must reproduce.
func (l *lowerer) allocateModifyTemps(target *ir.Expr) {
	if l.frame == nil || target == nil {
		return
	}
	capture := func(e *ir.Expr) {
		if e == nil || e.Kind == ir.ExprLiteral || e.Kind == ir.ExprIdentLiteral {
			return
		}
		l.frame.declare("$modify")
	}
	switch p := target.Payload.(type) {
	case *ir.IndexPayload:
		capture(p.Object)
		capture(p.Index)
	case *ir.MemberPayload:
		if target.Ref.Validate() && target.Ref.Kind == sema.RefTupleField {
			capture(p.Object)
		}
	}
}

// varDecl lowers a local declaration: the initializer lowers
// (and commits its out-vars) before this variable's slot is
// declared (V1 bindLocal order).
func (l *lowerer) varDecl(v *ast.VarDeclStmt) *ir.Stmt {
	d := v.Decl
	p := &ir.VarDeclPayload{Name: d.Name, NameSpan: d.NameSpan, Slot: -1}
	if d.Type != nil {
		p.Declared = l.convertBySpanPtr(d.Type)
	}
	if l.frame == nil {
		l.diag(RuleLowerFrameMismatch, v.Span(), "var decl outside a frame")
		if d.Init != nil {
			p.Init = l.expr(d.Init)
		}
		return &ir.Stmt{Kind: ir.StmtVarDecl, Span: v.Span_, Payload: p}
	}
	// Init-first allocation (out-vars in the initializer
	// take earlier slots, stock wire order), with the
	// pending count marking this declaration for anon
	// child-frame bases inside the initializer.
	l.frame.pending++
	if d.Init != nil {
		p.Init = l.expr(d.Init)
	}
	p.Slot = l.frame.declare(d.Name)
	l.frame.pending--
	return &ir.Stmt{Kind: ir.StmtVarDecl, Span: v.Span_, Payload: p}
}

func (l *lowerer) forStmt(v *ast.ForStmt, mk func(ir.StmtKind, ir.StmtPayload) *ir.Stmt) *ir.Stmt {
	p := &ir.ForPayload{}
	if v.Range != nil {
		r := v.Range
		rf := &ir.RangeForIR{Key: r.Key, KeySpan: r.KeySpan, KeySlot: -1, Value: r.Value, ValSpan: r.ValSpan, ValueSlot: -1}
		rf.Collection = l.expr(r.Expr)
		p.Range = rf
		l.frame.push()
		if rf.Key != "" {
			rf.KeySlot = l.frame.declare(rf.Key)
		}
		if rf.Value != "" {
			rf.ValueSlot = l.frame.declare(rf.Value)
		}
		p.Body = l.blockContents(v.Body)
		l.frame.pop()
	} else if v.Clause != nil {
		c := v.Clause
		fc := &ir.ForClauseIR{Var: c.Var, VarSpan: c.VarSpan, IterSlot: -1}
		fc.Start = l.expr(c.Start)
		fc.End = l.expr(c.End)
		if c.Step != nil {
			fc.Step = l.expr(c.Step)
		} else if rv, ok := l.res.ByNode[v]; ok && rv.HasStepDelta {
			fc.Step = synthStepExpr(rv.StepDelta, c.Span_)
		}
		p.Clause = fc
		l.frame.push()
		fc.IterSlot = l.frame.declare(c.Var)
		p.Body = l.blockContents(v.Body)
		l.frame.pop()
	} else {
		l.diag(RuleLowerUnsupported, v.Span(), "for statement with neither range nor clause")
	}
	return mk(ir.StmtFor, p)
}

func mapAssignOp(op ast.AssignOp) ir.AssignOp {
	switch op {
	case ast.AssignOpEq:
		return ir.AssignOpEq
	case ast.AssignOpAdd:
		return ir.AssignOpAdd
	case ast.AssignOpSub:
		return ir.AssignOpSub
	case ast.AssignOpMul:
		return ir.AssignOpMul
	case ast.AssignOpDiv:
		return ir.AssignOpDiv
	case ast.AssignOpMod:
		return ir.AssignOpMod
	case ast.AssignOpBitAnd:
		return ir.AssignOpBitAnd
	case ast.AssignOpBitOr:
		return ir.AssignOpBitOr
	case ast.AssignOpBitXor:
		return ir.AssignOpBitXor
	case ast.AssignOpShl:
		return ir.AssignOpShl
	case ast.AssignOpShr:
		return ir.AssignOpShr
	}
	return ir.AssignOpEq
}
