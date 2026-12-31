package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// checkBlock checks a braced block in a fresh scope.
func (c *checker) checkBlock(b *ast.BlockStmt) {
	if b == nil {
		return
	}
	c.pushScope()
	for _, s := range b.Stmts {
		c.checkStmt(s)
	}
	c.popScope()
}

// checkBlockShared checks a body block in the CURRENT scope:
// function bodies share their top block with the parameter
// scope and loop bodies share theirs with the loop-variable
// scope, so a body-top local redeclaring a parameter or loop
// variable is a same-scope duplicate (stock probes
// 2026-12-30), while nested blocks still shadow freely via
// checkBlock. The caller owns the scope's lifetime.
func (c *checker) checkBlockShared(b *ast.BlockStmt) {
	if b == nil {
		return
	}
	for _, s := range b.Stmts {
		c.checkStmt(s)
	}
}

// checkStmt is the single statement dispatcher: every visited
// statement node gets a Resolved entry (statements carry no
// Ref/Type of their own except the for-index facts).
func (c *checker) checkStmt(s ast.Stmt) {
	if s == nil {
		return
	}
	c.record(s, Resolved{})
	switch st := s.(type) {
	case *ast.BlockStmt:
		c.checkBlock(st)
	case *ast.ReturnStmt:
		c.checkReturn(st)
	case *ast.BreakStmt:
		if !c.loops.JumpOK(JumpBreak) {
			c.diagk(RuleSemaJumpOutsideLoop, DiagKindBreak, st.Span(), "Break should be used in for/while statements")
		}
	case *ast.ContinueStmt:
		if !c.loops.JumpOK(JumpContinue) {
			c.diagk(RuleSemaJumpOutsideLoop, DiagKindContinue, st.Span(), "Continue should be used in for/while statements")
		}
	case *ast.VarDeclStmt:
		c.checkVarDecl(st.Decl)
	case *ast.AssignStmt:
		c.checkAssign(st)
	case *ast.FuncPointAssignStmt:
		targetT := c.checkExpr(st.Target)
		if c.writeTargetReadonly(st.Target) {
			c.diagk(RuleSemaAssignMismatch, DiagKindReadonly, st.Span(), "read-only target %s cannot be modified", c.targetDisplay(st.Target))
		}
		c.checkAnonFunc(st.Value, &targetT)
	case *ast.SelfModifyStmt:
		t := c.checkExpr(st.Target)
		if c.writeTargetReadonly(st.Target) {
			c.diagk(RuleSemaAssignMismatch, DiagKindReadonly, st.Span(), "read-only target %s cannot be modified", c.targetDisplay(st.Target))
		}
		if !numericTarget(c.reg, t) {
			c.diagk(RuleSemaOperandInvalid, DiagKindIncrement, st.Span(), "++/-- requires a numeric target, actual %s", c.typeName(t))
		}
	case *ast.CallStmt:
		mode := CallPlain
		switch st.Kind {
		case ast.CallStart:
			mode = CallStart
		case ast.CallWait:
			mode = CallWait
		}
		c.checkCallNode(st, st.Callee, st.Args, mode)
	case *ast.ExprStmt:
		c.checkExpr(st.Expr)
	case *ast.IfStmt:
		c.checkCond(st.Cond)
		c.checkBlock(st.Then)
		if st.Else != nil {
			c.checkStmt(st.Else)
		}
	case *ast.WhileStmt:
		c.checkCond(st.Cond)
		c.loops.Enter()
		c.checkBlock(st.Body)
		c.loops.Exit()
	case *ast.ForStmt:
		c.checkFor(st)
	case *ast.SwitchStmt:
		c.checkSwitch(st)
	default:
		c.diag(RuleSemaUnhandled, s.Span(), "unhandled %s", humanConstruct(s))
	}
}

// needsTempShape reports whether an indexed-compound operand
// must be captured into a temp (bindIndexedUpdate /
// allocateModifyTemps shape rule).
func needsTempShape(e ast.Expr) bool {
	switch e.(type) {
	case *ast.LiteralExpr, *ast.IdentLiteralExpr:
		return false
	}
	return true
}

func numericTarget(reg *Registry, t TypeHandle) bool {
	if !t.Valid() {
		return false
	}
	car, ok := reg.ScalarCarrier(t)
	if !ok {
		return false
	}
	row, ok := dialect.CarrierOf(car)
	return ok && (row.Numeric || row.BoxedInt64)
}

func (c *checker) checkReturn(st *ast.ReturnStmt) {
	var rc retCtx
	if len(c.rets) > 0 {
		rc = c.rets[len(c.rets)-1]
	}
	if st.Value == nil {
		if rc.hasResult {
			c.diagk(RuleSemaReturnMismatch, DiagKindMustReturn, st.Span(), "return without a value in value-returning function")
		}
		return
	}
	if !rc.hasResult {
		c.checkExpr(st.Value)
		// A bare return value in a void/anon-void context is
		// only a mismatch inside a named func; graph event
		// bodies return void and stock rejects values there
		// too, so diagnose uniformly when a context exists.
		// Async contexts get their own message: stock maps
		// them to a distinct error code.
		if len(c.rets) > 0 {
			if rc.async {
				c.diagk(RuleSemaReturnMismatch, DiagKindAsyncReturn, st.Span(), "returning a value from an async function")
			} else {
				c.diagk(RuleSemaReturnMismatch, DiagKindVoidReturn, st.Span(), "returning a value from a void function")
			}
		}
		return
	}
	// Stock binds the return expression against the result
	// type (contextual literals, nil) but does NOT check the
	// value's type against it: string-from-int, float-from-
	// int, List<string>-from-List<int>, wrong tuple and
	// wrong entity<Comp> all compile in stock (probes
	// 2026-12-30, sema-verdicts fixtures). Decl-init and
	// assignment contexts DO check (AssignCompat).
	c.checkExprExpected(st.Value, rc.result)
}

// bodyHasValuedReturn reports whether a function body holds
// at least one `return <value>` statement anywhere — nested
// blocks and nested anon-func bodies included (stock
// Error_MissingReturn is syntactic: an if-only or
// while-only return satisfies it, and a return inside an
// anon func counts for the enclosing named func; anon
// funcs themselves are exempt, probes 2026-12-30).
func bodyHasValuedReturn(b *ast.BlockStmt) bool {
	return b != nil && stmtsHaveValuedReturn(b.Stmts)
}

func stmtsHaveValuedReturn(stmts []ast.Stmt) bool {
	for _, s := range stmts {
		if stmtHasValuedReturn(s) {
			return true
		}
	}
	return false
}

func stmtHasValuedReturn(s ast.Stmt) bool {
	switch st := s.(type) {
	case *ast.BlockStmt:
		return stmtsHaveValuedReturn(st.Stmts)
	case *ast.ReturnStmt:
		return st.Value != nil
	case *ast.IfStmt:
		if blockHasValuedReturn(st.Then) {
			return true
		}
		return st.Else != nil && stmtHasValuedReturn(st.Else)
	case *ast.WhileStmt:
		return blockHasValuedReturn(st.Body)
	case *ast.ForStmt:
		return blockHasValuedReturn(st.Body)
	case *ast.SwitchStmt:
		for _, cl := range st.Clauses {
			if stmtsHaveValuedReturn(cl.Body) {
				return true
			}
		}
		return false
	case *ast.VarDeclStmt:
		return st.Decl != nil && exprHasValuedReturn(st.Decl.Init)
	case *ast.AssignStmt:
		return exprHasValuedReturn(st.Target) || exprHasValuedReturn(st.Value)
	case *ast.FuncPointAssignStmt:
		return exprHasValuedReturn(st.Target) || exprHasValuedReturn(st.Value)
	case *ast.SelfModifyStmt:
		return exprHasValuedReturn(st.Target)
	case *ast.CallStmt:
		if exprHasValuedReturn(st.Callee) {
			return true
		}
		for _, a := range st.Args {
			if exprHasValuedReturn(a) {
				return true
			}
		}
		return false
	case *ast.ExprStmt:
		return exprHasValuedReturn(st.Expr)
	}
	return false
}

func blockHasValuedReturn(b *ast.BlockStmt) bool {
	return b != nil && stmtsHaveValuedReturn(b.Stmts)
}

// exprHasValuedReturn reports whether an expression subtree
// holds an anon func whose body contains a valued return.
func exprHasValuedReturn(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.AnonFuncExpr:
		return blockHasValuedReturn(v.Body)
	case *ast.BinaryExpr:
		return exprHasValuedReturn(v.Left) || exprHasValuedReturn(v.Right)
	case *ast.UnaryExpr:
		return exprHasValuedReturn(v.Value)
	case *ast.ParenExpr:
		return exprHasValuedReturn(v.Value)
	case *ast.CastExpr:
		return exprHasValuedReturn(v.Value)
	case *ast.CallExpr:
		if exprHasValuedReturn(v.Callee) {
			return true
		}
		for _, a := range v.Args {
			if exprHasValuedReturn(a) {
				return true
			}
		}
	case *ast.MemberExpr:
		return exprHasValuedReturn(v.Object)
	case *ast.IndexExpr:
		return exprHasValuedReturn(v.Object) || exprHasValuedReturn(v.Index)
	case *ast.GenericPostfixExpr:
		return exprHasValuedReturn(v.Object)
	case *ast.ListLitExpr:
		for _, el := range v.Elems {
			if exprHasValuedReturn(el) {
				return true
			}
		}
	case *ast.VectorLitExpr:
		for _, el := range v.Elems {
			if exprHasValuedReturn(el) {
				return true
			}
		}
	case *ast.MapLitExpr:
		for _, it := range v.Items {
			if exprHasValuedReturn(it.Key) || exprHasValuedReturn(it.Value) {
				return true
			}
		}
	case *ast.TupleLitExpr:
		for _, f := range v.Fields {
			if exprHasValuedReturn(f.Value) {
				return true
			}
		}
	case *ast.LocStringLitExpr:
		if exprHasValuedReturn(v.Text) {
			return true
		}
		return v.Args != nil && exprHasValuedReturn(v.Args)
	}
	return false
}

func (c *checker) checkVarDecl(decl *ast.VarDecl) {
	if decl == nil {
		return
	}
	var declared TypeHandle
	hasDeclared := false
	if decl.Type != nil {
		h, ok := c.resolveType(*decl.Type)
		if !ok {
			c.diag(RuleSemaTypeUnknown, decl.Type.Span(), "unknown variable type %s", decl.Type.Type.Name)
		} else {
			declared, hasDeclared = h, true
		}
	}
	var initT TypeHandle
	if decl.Init != nil {
		if hasDeclared {
			initT = c.checkExprExpected(decl.Init, declared)
		} else {
			initT = c.checkExpr(decl.Init)
		}
		if hasDeclared {
			if vv := c.valueOf(decl.Init); (vv.Type.Valid() || vv.Form.Kind == FormNil) &&
				!c.reg.CompatibleValue(declared, vv, AssignCompat(false)) {
				span := decl.NameSpan
				if span.StartLine == 0 {
					span = decl.Init.Span()
				}
				c.diagk(RuleSemaAssignMismatch, DiagKindInitializer, span, "initializer does not fit declared type %s of %s: actual %s", c.typeName(declared), decl.Name, c.typeNameOf(vv))
			}
		}
	}
	// Declare AFTER the initializer runs (bindLocal order:
	// bindExpectedType first, declareTypedSlot last), so a
	// same-named initializer reads the OUTER variable being
	// shadowed — `var rewardType ItemType = rewardType[key]`
	// indexes the outer List<ItemType>, it does not index the
	// scalar being declared. Anon-func initializers are
	// unaffected: their bodies check in fresh scopes that never
	// see enclosing locals.
	if hasDeclared {
		c.defineLocalChecked(decl.Name, declared, true, decl.NameSpan)
	} else {
		c.defineLocalChecked(decl.Name, initT, initT.Valid(), decl.NameSpan)
	}
}

// fieldIsReadonly reports whether a field declaration
// carries [readonly] (stock Error_Readonly on any write:
// plain, compound and ++/-- alike, component and graph
// fields; reads accept — probes 2026-12-30).
func fieldIsReadonly(fd *ast.FieldDecl) bool {
	if fd == nil {
		return false
	}
	for _, d := range fd.Decorators {
		if d.Kind == ast.DecoratorReadOnly {
			return true
		}
	}
	return false
}

// writeTargetReadonly reports whether an already-checked
// write target resolved to a [readonly] field (component
// property or graph field).
func (c *checker) writeTargetReadonly(target ast.Expr) bool {
	r, ok := c.res.ByNode[target]
	if !ok || !r.HasRef {
		return false
	}
	switch p := r.Ref.Payload.(type) {
	case *PropertyRefPayload:
		_, fd, ok2 := c.reg.FieldDecl(p.Owner, p.Member)
		return ok2 && fieldIsReadonly(fd)
	case *GraphFieldRefPayload:
		return c.graphFieldReadonly(p.Target, p.Field)
	case *SelfFieldRefPayload:
		return c.graphFieldReadonly(p.Graph, p.Field)
	}
	return false
}

func (c *checker) graphFieldReadonly(graph SymbolID, name string) bool {
	gd, ok := c.reg.declOf(graph).(*ast.GraphDecl)
	if !ok {
		return false
	}
	for i := range gd.Body {
		if fd, ok2 := gd.Body[i].(*ast.FieldDecl); ok2 && fd.Name == name {
			return fieldIsReadonly(fd)
		}
	}
	return false
}

// targetDisplay names an assignment target for diagnostics:
// the identifier/member being written, or its type when the
// target shape has no name.
func (c *checker) targetDisplay(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.IdentExpr:
		return v.Name
	case *ast.MemberExpr:
		return v.Name
	case *ast.IndexExpr:
		return c.targetDisplay(v.Object) + "[]"
	case *ast.ParenExpr:
		return c.targetDisplay(v.Value)
	}
	return c.typeNameOf(c.valueOf(e))
}

// indexKeyMismatch reports whether an indexed target's key
// already produced the bracket-anchored assignment
// diagnostic in the index check, so the assignment check
// must not cascade a second one.
func (c *checker) indexKeyMismatch(idx *ast.IndexExpr) bool {
	if idx == nil {
		return false
	}
	_, keyType, _, ok := c.reg.Decompose(c.valueOf(idx.Object).Type)
	if !ok {
		return false
	}
	kv := c.valueOf(idx.Index)
	if !kv.Type.Valid() && kv.Form.Kind != FormNil {
		return false
	}
	return !c.reg.CompatibleValue(keyType, kv, AssignCompat(false))
}

// assignableTargetShape reports whether an assignment
// target is a supported writable shape (identifier, member,
// or index — parenthesized targets are NOT supported, stock
// rejects them like literals and computed expressions).
func assignableTargetShape(e ast.Expr) bool {
	switch e.(type) {
	case *ast.IdentExpr, *ast.MemberExpr, *ast.IndexExpr:
		return true
	}
	return false
}

func (c *checker) checkAssign(st *ast.AssignStmt) {
	targetT := c.checkExpr(st.Target)
	if !assignableTargetShape(st.Target) {
		c.checkExpr(st.Value)
		c.diagk(RuleSemaAssignMismatch, DiagKindUnsupportedTarget, st.Span(), "assignment target type not yet supported: %s", c.typeNameOf(c.valueOf(st.Target)))
		c.record(st, Resolved{})
		return
	}
	if targetT.Valid() {
		c.checkExprExpected(st.Value, targetT)
	} else {
		c.checkExpr(st.Value)
	}
	if c.writeTargetReadonly(st.Target) {
		c.diagk(RuleSemaAssignMismatch, DiagKindReadonly, st.Span(), "read-only target %s cannot be modified", c.targetDisplay(st.Target))
		return
	}
	tv := c.valueOf(st.Target)
	vv := c.valueOf(st.Value)
	// Graph-field writes go through the write-mode core.
	if r, ok := c.res.ByNode[st.Target]; ok && r.HasRef &&
		(r.Ref.Kind == RefGraphField || r.Ref.Kind == RefSelfField) {
		editor := false
		if r.Ref.Kind == RefGraphField {
			if p, ok2 := r.Ref.Payload.(*GraphFieldRefPayload); ok2 {
				editor = p.Editor
			}
		}
		compound := isCompoundAssign(st.Op)
		// An invalid target type on a non-editor field was
		// already diagnosed at the member; editor fields have
		// no snapshot type yet and still reject via the core.
		if !targetT.Valid() && !editor {
			return
		}
		// Plain writes and editor/external writes (plain or
		// compound) go through the plain-fit core. Non-editor
		// compound writes fall through to the unified
		// compound typing below (compound.go), sharing the
		// categorization with local targets.
		if !compound || editor {
			if !c.reg.CompatibleValue(targetT, vv, GraphFieldCompat(editor)) {
				c.diagk(RuleSemaAssignMismatch, DiagKindGraphWrite, st.Span(), "graph field write rejected: cannot assign %s to %s", c.typeNameOf(vv), c.typeName(targetT))
			}
			return
		}
	}
	if !isCompoundAssign(st.Op) {
		idxTarget, _ := st.Target.(*ast.IndexExpr)
		if targetT.Valid() && (vv.Type.Valid() || vv.Form.Kind == FormNil) &&
			!c.indexKeyMismatch(idxTarget) &&
			!c.reg.CompatibleValue(targetT, vv, AssignCompat(false)) {
			c.diagk(RuleSemaAssignMismatch, DiagKindValueNotFit, st.Target.Span(), "cannot assign %s to %s", c.typeNameOf(vv), c.typeName(targetT))
		}
		return
	}
	op, known := st.Op.Binary()
	if !known {
		c.diagk(RuleSemaOperandInvalid, DiagKindUnknownCompound, st.Span(), "unknown compound op %v", st.Op)
		return
	}
	// Unified compound typing (compound.go): one verdict for
	// local/member/graph-field targets and one for indexed
	// elements; this checker only renders it.
	in := CompoundInput{Op: op, Site: SiteValue, Target: tv, TargetType: targetT, Value: vv}
	if idx, isIndex := st.Target.(*ast.IndexExpr); isIndex {
		in.Site = SiteIndexed
		in.Base = c.valueOf(idx.Object).Type
		in.Key = c.valueOf(idx.Index)
		// The indexed binary types against the element
		// value, not the index-read result (which may be
		// the element type only on a good key).
		if _, _, elem, ok := c.reg.Decompose(in.Base); ok {
			in.Target = RuntimeValue(elem)
			in.TargetType = elem
		}
	}
	c.renderCompoundVerdict(st, op, in, c.reg.TypeCompound(in))
	// Indexed temp capture mirrors the syntactic shape rule
	// (lower allocates $modify slots per operand by the same
	// shapes): an operand needs a temp unless it is a literal
	// or ident-literal that can be re-read cheaply.
	if idx, isIndex := st.Target.(*ast.IndexExpr); isIndex {
		if needsTempShape(idx.Object) || needsTempShape(idx.Index) {
			if r, ok := c.res.ByNode[st]; ok {
				r.TempCapture = true
				c.record(st, r)
			}
		}
	}
}

// renderCompoundVerdict turns a TypeCompound verdict into
// the single diagnostic for this statement (anchor: the
// statement span). FailKeyNotFit renders nothing: the index
// check already diagnosed the bracket.
func (c *checker) renderCompoundVerdict(st *ast.AssignStmt, op ast.BinaryOp, in CompoundInput, v CompoundVerdict) {
	if v.OK || v.Fail == FailKeyNotFit {
		return
	}
	// An invalid indexed element type was already diagnosed
	// at the index read; do not cascade.
	if in.Site == SiteIndexed && !in.TargetType.Valid() {
		return
	}
	targetT := in.TargetType
	vv := in.Value
	switch v.Fail {
	case FailExternalTarget:
		c.diagk(RuleSemaAssignMismatch, DiagKindGraphWrite, st.Span(), "graph field write rejected: cannot assign %s to %s", c.typeNameOf(vv), c.typeName(targetT))
	case FailValueNotFit:
		c.diagk(RuleSemaAssignMismatch, DiagKindValueNotFit, st.Span(), "compound result does not fit target: result %s, target %s", c.typeNameOf(vv), c.typeName(targetT))
	case FailResultNotFit:
		c.diagk(RuleSemaAssignMismatch, DiagKindResultNotFit, st.Span(), "compound result does not fit target: result %s, target %s", c.typeName(v.Result), c.typeName(targetT))
	case FailOperatorInvalid:
		c.diagk(RuleSemaOperandInvalid, operandCategoryKind(v.Category), st.Span(), "compound operands invalid: %s ('%s' on %s and %s)", v.Category, binaryOpText(op), c.typeNameOf(in.Target), c.typeNameOf(vv))
	}
}

func (c *checker) checkCond(e ast.Expr) {
	if e == nil {
		return
	}
	c.beginHeader()
	c.checkExpr(e)
	c.endHeader()
	if !c.reg.ConditionOK(c.valueOf(e)) {
		if r, ok := c.res.ByNode[e]; ok && r.HasType {
			c.diag(RuleSemaConditionInvalid, e.Span(), "condition operand invalid: actual %s", c.typeNameOf(c.valueOf(e)))
		}
	}
}

func (c *checker) checkFor(st *ast.ForStmt) {
	// Header operands check in the ENCLOSING scope: their
	// out-var outputs commit there and stay visible after
	// the loop (stock probe 2026-12-30; commitOutputs
	// before bindLoopBody). Only the loop variables
	// (iter/key/value) are scoped to the body.
	c.beginHeader()
	res := Resolved{}
	var keyT, elemT, iterT TypeHandle
	var keyOK, elemOK, iterOK bool
	if st.Range != nil {
		collT := c.checkExpr(st.Range.Expr)
		c.commitOutputs() // later header operands see earlier outputs
		keyT, elemT, keyOK = c.reg.RangeTypes(collT)
		elemOK = keyOK
		if !keyOK && collT.Valid() {
			span := st.Range.KeySpan
			if span.StartLine == 0 {
				span = st.Range.Expr.Span()
			}
			c.diagk(RuleSemaOperandInvalid, DiagKindForRange, span, "for-range operand is not a collection: actual %s", c.typeName(collT))
		}
	}
	if st.Clause != nil {
		cl := st.Clause
		c.checkExpr(cl.Start)
		c.commitOutputs()
		c.checkExpr(cl.End)
		c.commitOutputs()
		args := []CastValue{c.valueOf(cl.Start), c.valueOf(cl.End)}
		if cl.Step != nil {
			c.checkExpr(cl.Step)
			args = append(args, c.valueOf(cl.Step))
		}
		plan, ok := c.reg.IndexPlanFor(args)
		if !ok {
			span := cl.VarSpan
			if span.StartLine == 0 {
				span = st.Span()
			}
			c.diagk(RuleSemaOperandInvalid, DiagKindForIndex, span, "for-index operands invalid: start %s, end %s", c.typeNameOf(args[0]), c.typeNameOf(args[1]))
		} else {
			iterT, iterOK = plan.VarType, true
			if plan.SynthesizedStep {
				res.StepDelta = plan.StepLiteral
				res.HasStepDelta = true
			}
		}
	}
	c.record(st, res)
	c.endHeader()
	c.pushScope()
	if st.Range != nil {
		c.defineLocalChecked(st.Range.Key, keyT, keyOK, st.Range.KeySpan)
		c.defineLocalChecked(st.Range.Value, elemT, elemOK, st.Range.ValSpan)
	}
	if st.Clause != nil {
		c.defineLocalChecked(st.Clause.Var, iterT, iterOK, st.Clause.VarSpan)
	}
	c.loops.Enter()
	c.checkBlockShared(st.Body)
	c.loops.Exit()
	c.popScope()
}

// checkSwitch checks operands and bodies (stock probe
// 2026-12-30): the subject evaluates once into a capture
// slot, cases compare for equality in order (duplicates
// accepted, no fallthrough), break/continue target enclosing
// loops only, and default must appear at most once as the
// last clause (Error_SwitchDefault otherwise). Empty and
// default-only switches are valid.
func (c *checker) checkSwitch(st *ast.SwitchStmt) {
	c.beginHeader()
	c.checkExpr(st.Subject)
	c.commitOutputs()
	var cases []CastValue
	for i, cl := range st.Clauses {
		if cl.IsDefault() && i != len(st.Clauses)-1 {
			c.diag(RuleSemaSwitchDefault, cl.Span_, "default must appear at most once and be the last switch label")
		}
		if cl.Value != nil {
			c.checkExpr(cl.Value)
			c.commitOutputs()
			cases = append(cases, c.valueOf(cl.Value))
		}
	}
	c.endHeader()
	if !SwitchOperandsOK(c.valueOf(st.Subject), cases) {
		if r, ok := c.res.ByNode[st.Subject]; ok && r.HasType {
			c.diagk(RuleSemaOperandInvalid, DiagKindSwitchOperands, st.Subject.Span(), "switch operands invalid: subject %s with %d case value(s)", c.typeNameOf(c.valueOf(st.Subject)), len(cases))
		}
	}
	for _, cl := range st.Clauses {
		c.pushScope()
		for _, s := range cl.Body {
			c.checkStmt(s)
		}
		c.popScope()
	}
}
