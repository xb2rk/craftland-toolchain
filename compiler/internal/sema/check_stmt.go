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
		tb := c.checkExprBinding(st.Target, nil)
		targetT := tb.Value.Type
		if c.assignPlace(st.Target, tb).Readonly {
			c.diagk(RuleSemaAssignMismatch, DiagKindReadonly, st.Span(), "read-only target %s cannot be modified", c.targetDisplay(st.Target, tb.Value))
		}
		c.checkAnonFunc(st.Value, &targetT)
	case *ast.SelfModifyStmt:
		tb := c.checkExprBinding(st.Target, nil)
		t := tb.Value.Type
		if c.assignPlace(st.Target, tb).Readonly {
			c.diagk(RuleSemaAssignMismatch, DiagKindReadonly, st.Span(), "read-only target %s cannot be modified", c.targetDisplay(st.Target, tb.Value))
		}
		if !numericTarget(c.reg, t) {
			c.diagk(RuleSemaOperandInvalid, DiagKindIncrement, st.Span(), "++/-- requires a numeric target, actual %s", c.typeName(t))
		}
		c.stampTempCapture(st, st.Target, tb)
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

// needsTempShape reports whether a compound-write operand
// must be captured into a $modify temp (bindIndexedUpdate
// shape rule): literals and ident-literals re-read cheaply
// and stay capture-free; parentheses unwrap first, matching
// the IR shapes lower produces for the same operands.
func needsTempShape(e ast.Expr) bool {
	for {
		if p, ok := e.(*ast.ParenExpr); ok {
			e = p.Value
			continue
		}
		break
	}
	switch e.(type) {
	case *ast.LiteralExpr, *ast.IdentLiteralExpr:
		return false
	}
	return true
}

// stampTempCapture records the per-operand $modify capture
// need for a compound write (indexed operands, tuple-field
// receiver) on the statement record. Lower allocates the
// temp slots from this stamp and copies it onto the IR
// payloads; emit reads the IR stamps — no downstream stage
// re-decides capture from operand shapes.
func (c *checker) stampTempCapture(stmt ast.Stmt, target ast.Expr, tb binding) {
	for {
		if p, ok := target.(*ast.ParenExpr); ok {
			target = p.Value
			continue
		}
		break
	}
	var objTemp, idxTemp bool
	switch t := target.(type) {
	case *ast.IndexExpr:
		objTemp = needsTempShape(t.Object)
		idxTemp = needsTempShape(t.Index)
	case *ast.MemberExpr:
		isTuple := tb.HasRef && tb.Ref.Kind == RefTupleField
		if !isTuple {
			// Parenthesized targets lose the binding ref at
			// the paren node; the unwrapped member record
			// still carries it.
			if r, ok := c.res.ByNode[target]; ok && r.HasRef && r.Ref.Kind == RefTupleField {
				isTuple = true
			}
		}
		if isTuple {
			objTemp = needsTempShape(t.Object)
		}
	default:
		return
	}
	if !objTemp && !idxTemp {
		return
	}
	if r, ok := c.res.ByNode[stmt]; ok {
		r.TempCaptureObject = objTemp
		r.TempCaptureIndex = idxTemp
		c.record(stmt, r)
	}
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
			if rc.event {
				// Event listeners cannot return values
				// (stock Error_NoReturnValueInEvent at
				// the returned value, any type).
				c.diagk(RuleSemaReturnMismatch, DiagKindEventReturnValue, st.Value.Span(), "event listener cannot return a value")
			} else if rc.async {
				c.diagk(RuleSemaReturnMismatch, DiagKindAsyncReturn, st.Span(), "returning a value from an async function")
			} else {
				// Stock anchors at the returned value for
				// expression values (probe
				// v1carrier_ReturnUndeclared) and at the
				// return statement for literal values
				// (verdicts void-return-value).
				span := st.Value.Span()
				if _, isLit := st.Value.(*ast.LiteralExpr); isLit {
					span = st.Span()
				}
				c.diagk(RuleSemaReturnMismatch, DiagKindVoidReturn, span, "returning a value from a void function")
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

// bodyHasAnyReturn reports whether a function body holds
// at least one return statement anywhere — nested blocks
// and nested anon-func bodies included (stock
// Error_MissingReturn is syntactic: an if-only or
// while-only return satisfies it, a bare return satisfies
// it too and is diagnosed separately as MustReturnValue,
// and a return inside an anon func counts for the
// enclosing named func; anon funcs themselves are exempt,
// probes 2026-12-30).
func bodyHasAnyReturn(b *ast.BlockStmt) bool {
	return b != nil && stmtsHaveReturn(b.Stmts, false)
}

func stmtsHaveReturn(stmts []ast.Stmt, valuedOnly bool) bool {
	for _, s := range stmts {
		if stmtHasReturn(s, valuedOnly) {
			return true
		}
	}
	return false
}

func stmtHasReturn(s ast.Stmt, valuedOnly bool) bool {
	switch st := s.(type) {
	case *ast.BlockStmt:
		return stmtsHaveReturn(st.Stmts, valuedOnly)
	case *ast.ReturnStmt:
		return st.Value != nil || !valuedOnly
	case *ast.IfStmt:
		if blockHasReturn(st.Then, valuedOnly) {
			return true
		}
		return st.Else != nil && stmtHasReturn(st.Else, valuedOnly)
	case *ast.WhileStmt:
		return blockHasReturn(st.Body, valuedOnly)
	case *ast.ForStmt:
		return blockHasReturn(st.Body, valuedOnly)
	case *ast.SwitchStmt:
		for _, cl := range st.Clauses {
			if stmtsHaveReturn(cl.Body, valuedOnly) {
				return true
			}
		}
		return false
	case *ast.VarDeclStmt:
		return st.Decl != nil && exprHasReturn(st.Decl.Init, valuedOnly)
	case *ast.AssignStmt:
		return exprHasReturn(st.Target, valuedOnly) || exprHasReturn(st.Value, valuedOnly)
	case *ast.FuncPointAssignStmt:
		return exprHasReturn(st.Target, valuedOnly) || exprHasReturn(st.Value, valuedOnly)
	case *ast.SelfModifyStmt:
		return exprHasReturn(st.Target, valuedOnly)
	case *ast.CallStmt:
		if exprHasReturn(st.Callee, valuedOnly) {
			return true
		}
		for _, a := range st.Args {
			if exprHasReturn(a, valuedOnly) {
				return true
			}
		}
		return false
	case *ast.ExprStmt:
		return exprHasReturn(st.Expr, valuedOnly)
	}
	return false
}

func blockHasReturn(b *ast.BlockStmt, valuedOnly bool) bool {
	return b != nil && stmtsHaveReturn(b.Stmts, valuedOnly)
}

// exprHasReturn reports whether an expression subtree
// holds an anon func whose body contains a (valued, when
// valuedOnly) return.
func exprHasReturn(e ast.Expr, valuedOnly bool) bool {
	found := false
	ast.WalkExpr(e, func(n ast.Expr) bool {
		if af, ok := n.(*ast.AnonFuncExpr); ok {
			if blockHasReturn(af.Body, valuedOnly) {
				found = true
			}
			return false
		}
		return true
	})
	return found
}

// checkOutParamsAssigned enforces stock's
// Error_OutParamMissAssignment presence rule: every out
// parameter must be assigned somewhere in the body (any
// path counts — probes 2026-12-31: branch-only and
// compound assignments satisfy it; never-assigned rejects
// at the parameter's decl span).
func (c *checker) checkOutParamsAssigned(sig ResolvedSig, body *ast.BlockStmt) {
	if body == nil {
		return
	}
	for _, p := range sig.Params {
		if !p.Out {
			continue
		}
		if !outParamAssigned(body, p.Name) {
			c.diagk(RuleSemaCallMode, DiagKindOutParamMiss, p.DeclSpan,
				"The out parameter '%s' must be assigned a value before function returns. Fix: Add an assignment like '%s = value' somewhere in the function body", p.Name, p.Name)
		}
	}
}

// outParamAssigned reports whether any assignment in the
// body targets the named variable (root ident of the
// target; nested anon bodies do not count — their locals
// are their own).
func outParamAssigned(body *ast.BlockStmt, name string) bool {
	return body != nil && stmtsAssignTo(body.Stmts, name)
}

func stmtsAssignTo(stmts []ast.Stmt, name string) bool {
	for _, s := range stmts {
		if stmtAssignsTo(s, name) {
			return true
		}
	}
	return false
}

func stmtAssignsTo(s ast.Stmt, name string) bool {
	switch st := s.(type) {
	case *ast.BlockStmt:
		return stmtsAssignTo(st.Stmts, name)
	case *ast.AssignStmt:
		return targetRootName(st.Target) == name
	case *ast.FuncPointAssignStmt:
		return targetRootName(st.Target) == name
	case *ast.SelfModifyStmt:
		return targetRootName(st.Target) == name
	case *ast.IfStmt:
		if st.Then != nil && stmtsAssignTo(st.Then.Stmts, name) {
			return true
		}
		return st.Else != nil && stmtAssignsTo(st.Else, name)
	case *ast.WhileStmt:
		return st.Body != nil && stmtsAssignTo(st.Body.Stmts, name)
	case *ast.ForStmt:
		return st.Body != nil && stmtsAssignTo(st.Body.Stmts, name)
	case *ast.SwitchStmt:
		for _, cl := range st.Clauses {
			if stmtsAssignTo(cl.Body, name) {
				return true
			}
		}
	}
	return false
}

// targetRootName returns the root identifier name of an
// assignment target (member/index/paren chains unwrap to
// their object root).
func targetRootName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.IdentExpr:
		return t.Name
	case *ast.MemberExpr:
		return targetRootName(t.Object)
	case *ast.IndexExpr:
		return targetRootName(t.Object)
	case *ast.ParenExpr:
		return targetRootName(t.Value)
	case *ast.GenericPostfixExpr:
		return targetRootName(t.Object)
	}
	return ""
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
			c.diagGenericArgFailures(*decl.Type)
			c.diag(RuleSemaTypeUnknown, decl.Type.Span(), "unknown variable type %s", decl.Type.Type.Name)
			// No initializer to infer from either: a
			// failed declared type leaves the variable
			// type undeterminable — stock pairs
			// Error_TypeUndefined at the type with
			// Error_UnableDetermineLocalVarType at the
			// var name (REA probes 2027-01-02: bare
			// unknown and generic). A name that exists
			// in some tier but is merely not visible
			// here (bare builtin enum without import,
			// visibility matrix) keeps only the
			// TypeUndefined diag, as does any declared
			// type with an initializer.
			if decl.Init == nil && (decl.Type.Type.Kind == ast.TypeGeneric || !c.reg.typeNameExists(decl.Type.Type.Name)) {
				c.diagk(RuleSemaTypeUnknown, DiagKindUnableDetermineLocal, decl.NameSpan, "cannot determine type for variable '%s'", decl.Name)
			}
		} else {
			declared, hasDeclared = h, true
		}
	}
	var initT TypeHandle
	if decl.Init != nil {
		var vv CastValue
		unresolvedBefore := c.unresolvedSeen
		if hasDeclared {
			vv = c.checkExprExpectedFull(decl.Init, declared)
		} else {
			vv = c.checkExprFull(decl.Init)
		}
		initT = vv.Type
		if hasDeclared {
			// Stock treats an invalid-typed initializer as
			// Nil at decl-init: the mismatch cascades beside
			// whatever diagnosed the initializer (probes
			// 2026-12-31: unresolved name, failed call, failed
			// operator — all report "actually Nil"), unless
			// the declared type accepts Nil (object targets).
			// The cascade is also gated by the per-function
			// unresolved abort: an initializer checked after
			// the function's first unresolved failure does
			// not cascade again (probe u6).
			fitValue := vv
			if !vv.Type.Valid() && vv.Form.Kind != FormNil {
				fitValue = NilCastValue()
			}
			// Bitwise-rooted failures already reported their
			// fold diags; stock adds no Nil cascade for them.
			if !vv.Form.BitwiseFailed && !unresolvedBefore && !c.reg.compatibleValue(declared, fitValue, AssignCompat(false)) {
				span := decl.NameSpan
				if span.StartLine == 0 {
					span = decl.Init.Span()
				}
				actual := c.typeNameOf(vv)
				if !vv.Type.Valid() && vv.Form.Kind != FormNil {
					actual = "Nil"
				}
				c.diagk(RuleSemaAssignMismatch, DiagKindInitializer, span, "initializer does not fit declared type %s of %s: actual %s", c.typeName(declared), decl.Name, actual)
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
		c.defineLocalChecked(decl.Name, declared, true, decl.NameSpan, decl.NameSpan)
	} else {
		c.defineLocalChecked(decl.Name, initT, initT.Valid(), decl.NameSpan, decl.NameSpan)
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

// assignPlace classifies a checked write target into the
// one Place shape: declared type and read value from the
// target binding, readonly/editor facts from its ref
// payload, index base/key from the binding's captured
// index operands (indexed targets only).
func (c *checker) assignPlace(target ast.Expr, tb binding) Place {
	p := Place{Type: tb.Value.Type, Read: tb.Value}
	if tb.HasRef {
		switch pl := tb.Ref.Payload.(type) {
		case *PropertyRefPayload:
			_, fd, ok2 := c.reg.fieldDecl(pl.Owner, pl.Member)
			p.Readonly = ok2 && fieldIsReadonly(fd)
		case *GraphFieldRefPayload:
			p.External = pl.Editor
			p.Readonly = c.graphFieldReadonly(pl.Target, pl.Field)
		case *SelfFieldRefPayload:
			p.Readonly = c.graphFieldReadonly(pl.Graph, pl.Field)
		}
	}
	if _, isIndex := target.(*ast.IndexExpr); isIndex {
		p.Index = &IndexPlace{Base: tb.idxObj.Type, Key: tb.idxKey}
	}
	return p
}

func (c *checker) graphFieldReadonly(graph SymbolID, name string) bool {
	fact, ok := c.reg.fieldFactIn(graph, name)
	return ok && fact.Readonly
}

// targetDisplay names an assignment target for diagnostics:
// the identifier/member being written, or its type when the
// target shape has no name.
func (c *checker) targetDisplay(e ast.Expr, fallback CastValue) string {
	switch v := e.(type) {
	case *ast.IdentExpr:
		return v.Name
	case *ast.MemberExpr:
		return v.Name
	case *ast.IndexExpr:
		return c.targetDisplay(v.Object, fallback) + "[]"
	case *ast.ParenExpr:
		return c.targetDisplay(v.Value, fallback)
	}
	return c.typeNameOf(fallback)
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

// isScriptFuncName reports whether name resolves to a
// callable declaration (own-graph, project/editor header,
// or imported builtin) rather than a plain value.
func (c *checker) isScriptFuncName(name string) bool {
	if c.hasGraph && len(c.reg.graphFuncCandidates(c.graphID, name)) > 0 {
		return true
	}
	for _, origin := range []Origin{OriginProject, OriginEditor} {
		if res := c.reg.resolve(c.mod, origin, KindFunc, name, origin == OriginEditor); res.Status == LookupFound {
			return true
		}
	}
	imported := map[Module]bool{}
	for _, im := range c.reg.ImportsOf(c.mod) {
		imported[im.Module] = true
	}
	for _, e := range c.reg.Entries(KindFunc, name) {
		mod := e.Symbol.ID.Module
		if mod.Origin == OriginBuiltin && imported[mod] {
			return true
		}
	}
	return false
}

// isScriptEventName reports whether name resolves to an
// event declaration visible from this module.
func (c *checker) isScriptEventName(name string) bool {
	for _, origin := range []Origin{OriginProject, OriginEditor, OriginBuiltin} {
		if res := c.reg.resolve(c.mod, origin, KindEvent, name, origin == OriginEditor); res.Status == LookupFound {
			return true
		}
	}
	return false
}

func (c *checker) checkAssign(st *ast.AssignStmt) {
	// Assigning to a function or event name is stock's
	// ModifyScriptFunc/ModifyScriptEvent, diagnosed before
	// target resolution would report it as a value mismatch
	// (probes 2026-12-31). Locals/fields shadowing those
	// names assign normally.
	if id, isIdent := st.Target.(*ast.IdentExpr); isIdent && !c.isValueIdent(id.Name) {
		if c.isScriptFuncName(id.Name) {
			c.diagk(RuleSemaAssignMismatch, DiagKindModifyScriptFunc, id.Span(), "Functions defined by scripts cannot be modified: %s", id.Name)
			c.checkExpr(st.Value)
			c.record(st, Resolved{})
			return
		}
		if c.isScriptEventName(id.Name) {
			c.diagk(RuleSemaAssignMismatch, DiagKindModifyScriptEvent, id.Span(), "Event defined by scripts cannot be modified: %s", id.Name)
			c.checkExpr(st.Value)
			c.record(st, Resolved{})
			return
		}
	}
	tb := c.checkExprBinding(st.Target, nil)
	targetT := tb.Value.Type
	if !assignableTargetShape(st.Target) {
		c.checkExpr(st.Value)
		c.diagk(RuleSemaAssignMismatch, DiagKindUnsupportedTarget, st.Span(), "assignment target type not yet supported: %s", c.typeNameOf(tb.Value))
		c.record(st, Resolved{})
		return
	}
	var vv CastValue
	if targetT.Valid() {
		vv = c.checkExprExpectedFull(st.Value, targetT)
	} else {
		vv = c.checkExprFull(st.Value)
	}
	place := c.assignPlace(st.Target, tb)
	// Readonly is diagnosed only after the value fits the
	// target (stock order, probes 2026-12-31: a mistyped
	// value reports AssignmentTypeNotMatch, a fitting value
	// reports Readonly). Each branch below emits its fit
	// diagnostic first, then the readonly one when fit.
	// Graph-field writes go through the write-mode core.
	if tb.HasRef && (tb.Ref.Kind == RefGraphField || tb.Ref.Kind == RefSelfField) {
		editor := place.External
		compound := isCompoundAssign(st.Op)
		// An invalid target type on a non-editor field was
		// already diagnosed at the member; editor fields have
		// no snapshot type yet and still reject via the core.
		if !targetT.Valid() && !editor {
			return
		}
		// Plain writes go through the plain-fit core.
		// Compound writes (editor/external included) fall
		// through to the unified compound typing below
		// (compound.go), sharing categorization with local
		// targets; external places reject there.
		if !compound {
			if !c.reg.compatibleValue(targetT, vv, GraphFieldCompat(editor)) {
				c.diagk(RuleSemaAssignMismatch, DiagKindGraphWrite, st.Span(), "graph field write rejected: cannot assign %s to %s", c.typeNameOf(vv), c.typeName(targetT))
			} else if place.Readonly {
				c.diagk(RuleSemaAssignMismatch, DiagKindReadonly, st.Span(), "read-only target %s cannot be modified", c.targetDisplay(st.Target, tb.Value))
			}
			return
		}
	}
	if !isCompoundAssign(st.Op) {
		// An indexed target whose key already produced the
		// bracket-anchored diagnostic must not cascade a
		// second assignment diagnostic.
		keyMismatch := place.Index != nil &&
			c.reg.indexVerdictOf(place.Index.Base, place.Index.Key).Fail == IndexKeyNotFit
		fitted := true
		if targetT.Valid() && (vv.Type.Valid() || vv.Form.Kind == FormNil) &&
			!keyMismatch &&
			!c.reg.compatibleValue(targetT, vv, AssignCompat(false)) {
			c.diagk(RuleSemaAssignMismatch, DiagKindValueNotFit, st.Target.Span(), "cannot assign %s to %s", c.typeNameOf(vv), c.typeName(targetT))
			fitted = false
		}
		if fitted && place.Readonly {
			c.diagk(RuleSemaAssignMismatch, DiagKindReadonly, st.Span(), "read-only target %s cannot be modified", c.targetDisplay(st.Target, tb.Value))
		}
		return
	}
	op, known := st.Op.Binary()
	if !known {
		c.diagk(RuleSemaOperandInvalid, DiagKindUnknownCompound, st.Span(), "unknown compound op %v", st.Op)
		return
	}
	// Unified compound typing (compound.go) over the one
	// Place shape; this checker only renders the verdict.
	if place.Indexed() {
		// The indexed binary types against the element
		// value, not the index-read result (which may be
		// the element type only on a good key).
		if _, _, elem, ok := c.reg.decompose(place.Index.Base); ok {
			place.Type = elem
			place.Read = RuntimeValue(elem)
		}
	}
	// Readonly ordering (stock probes 2026-12-31): a value
	// that does not fit the target reports the assignment
	// mismatch; a fitting compound write to a readonly
	// target reports Readonly after the operator verdict.
	if place.Readonly && place.Type.Valid() &&
		!c.reg.compatibleValue(place.Type, vv, AssignCompat(false)) {
		c.diagk(RuleSemaAssignMismatch, DiagKindValueNotFit, st.Target.Span(), "cannot assign %s to %s", c.typeNameOf(vv), c.typeName(place.Type))
	} else {
		v := c.reg.typeCompound(place, op, vv)
		c.renderCompoundVerdict(st, op, place, vv, v)
		if v.OK && place.Readonly {
			c.diagk(RuleSemaAssignMismatch, DiagKindReadonly, st.Span(), "read-only target %s cannot be modified", c.targetDisplay(st.Target, tb.Value))
		}
	}
	c.stampTempCapture(st, st.Target, tb)
}

// renderCompoundVerdict turns a TypeCompound verdict into
// the single diagnostic for this statement (anchor: the
// statement span). FailKeyNotFit renders nothing: the index
// check already diagnosed the bracket.
func (c *checker) renderCompoundVerdict(st *ast.AssignStmt, op ast.BinaryOp, place Place, vv CastValue, v CompoundVerdict) {
	if v.OK || v.Fail == FailKeyNotFit {
		return
	}
	// An invalid indexed element type was already diagnosed
	// at the index read; do not cascade. The same gate
	// covers plain targets/operands: an unresolved target
	// or RHS type was already diagnosed at its site
	// (REA probes 2027-01-02: `y += 1` undeclared and
	// `x += UndefinedVar` report only the undefined name).
	if !place.Type.Valid() || (!vv.Type.Valid() && vv.Form.Kind != FormNil) {
		return
	}
	targetT := place.Type
	switch v.Fail {
	case FailExternalTarget:
		c.diagk(RuleSemaAssignMismatch, DiagKindGraphWrite, st.Span(), "graph field write rejected: cannot assign %s to %s", c.typeNameOf(vv), c.typeName(targetT))
	case FailValueNotFit:
		c.diagk(RuleSemaAssignMismatch, DiagKindValueNotFit, st.Span(), "compound result does not fit target: result %s, target %s", c.typeNameOf(vv), c.typeName(targetT))
	case FailResultNotFit:
		c.diagk(RuleSemaAssignMismatch, DiagKindResultNotFit, st.Span(), "compound result does not fit target: result %s, target %s", c.typeName(v.Result), c.typeName(targetT))
	case FailOperatorInvalid:
		c.diagk(RuleSemaOperandInvalid, v.Category.DiagKind(), st.Span(), "compound operands invalid: %s ('%s' on %s and %s)", v.Category, binaryOpText(op), c.typeNameOf(place.Read), c.typeNameOf(vv))
	}
}

func (c *checker) checkCond(e ast.Expr) {
	if e == nil {
		return
	}
	c.beginHeader()
	cv := c.checkExprFull(e)
	c.endHeader()
	if !c.reg.conditionOK(cv) && cv.Type.Valid() {
		c.diag(RuleSemaConditionInvalid, e.Span(), "condition operand invalid: actual %s", c.typeNameOf(cv))
	}
}

// isConstBound reports whether a for-index bound is a
// constant literal (parentheses and unary +/- allowed):
// two-part loops may omit the step only for constant
// boundaries (stock Error_ForLoopStepValueOmitted).
func isConstBound(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.LiteralExpr:
		return true
	case *ast.ParenExpr:
		return isConstBound(v.Value)
	case *ast.UnaryExpr:
		return (v.Op == ast.OpNeg || v.Op == ast.OpPos) && isConstBound(v.Value)
	}
	return false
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
		keyT, elemT, keyOK = c.reg.rangeTypes(collT)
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
		startVal := c.checkExprFull(cl.Start)
		c.commitOutputs()
		endVal := c.checkExprFull(cl.End)
		c.commitOutputs()
		args := []CastValue{startVal, endVal}
		if cl.Step != nil {
			args = append(args, c.checkExprFull(cl.Step))
		}
		plan, ok := c.reg.indexPlanFor(args)
		if !ok && cl.Step == nil && !(isConstBound(cl.Start) && isConstBound(cl.End)) {
			// Two-part for-index with a non-constant
			// boundary: stock requires the explicit step
			// (Error_ForLoopStepValueOmitted at the loop
			// variable). The variable still types from
			// the start operand so the body checks.
			span := cl.VarSpan
			if span.StartLine == 0 {
				span = st.Span()
			}
			c.diagk(RuleSemaOperandInvalid, DiagKindForStepOmitted, span, "for loop step value omitted with non-constant boundary")
			if startVal.Type.Valid() {
				iterT, iterOK = startVal.Type, true
			}
		} else if !ok {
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
		c.defineLocalChecked(st.Range.Key, keyT, keyOK, st.Range.KeySpan, st.Range.KeySpan)
		c.defineLocalChecked(st.Range.Value, elemT, elemOK, st.Range.ValSpan, st.Range.ValSpan)
	}
	if st.Clause != nil {
		c.defineLocalChecked(st.Clause.Var, iterT, iterOK, st.Clause.VarSpan, st.Clause.VarSpan)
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
	subjVal := c.checkExprFull(st.Subject)
	c.commitOutputs()
	var cases []CastValue
	for i, cl := range st.Clauses {
		if cl.IsDefault() && i != len(st.Clauses)-1 {
			c.diag(RuleSemaSwitchDefault, cl.Span_, "default must appear at most once and be the last switch label")
		}
		if cl.Value != nil {
			cv := c.checkExprFull(cl.Value)
			c.commitOutputs()
			cases = append(cases, cv)
		}
	}
	c.endHeader()
	if !SwitchOperandsOK(subjVal, cases) && subjVal.Type.Valid() {
		c.diagk(RuleSemaOperandInvalid, DiagKindSwitchOperands, st.Subject.Span(), "switch operands invalid: subject %s with %d case value(s)", c.typeNameOf(subjVal), len(cases))
	}
	for _, cl := range st.Clauses {
		c.pushScope()
		for _, s := range cl.Body {
			c.checkStmt(s)
		}
		c.popScope()
	}
}
