package sema

import (
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/frontend/ast"
)

func (c *checker) checkCallExpr(call *ast.CallExpr) TypeInfo {
	return c.checkCallNode(call, call.Callee, call.Args, call.Span_, callExprMode)
}

func (c *checker) checkCallStmt(stmt *ast.CallStmt) TypeInfo {
	return c.checkCallNode(stmt, stmt.Callee, stmt.Args, stmt.Span_, callModeOf(stmt.Kind))
}

// callMode mirrors V1 CallIR modes (binding_calls.go acceptCallMode).
type callMode uint8

const (
	callExprMode callMode = iota
	callStmtMode
	callStartMode
	callWaitMode
)

func callModeOf(k ast.CallKind) callMode {
	switch k {
	case ast.CallStart:
		return callStartMode
	case ast.CallWait:
		return callWaitMode
	default:
		return callStmtMode
	}
}

// acceptCallMode mirrors V1 acceptCallMode (binding_calls.go:220-231).
func (c *checker) acceptCallMode(mode callMode, asyncCallee, hasResult bool) bool {
	switch mode {
	case callStartMode:
		return asyncCallee
	case callWaitMode:
		return asyncCallee && c.asyncCtx
	case callExprMode:
		return !asyncCallee && hasResult
	default:
		return !asyncCallee || c.asyncCtx
	}
}

func (c *checker) calleeIsAsync(callee ast.Expr, sig *ast.Signature, sym *Symbol) bool {
	if sym != nil {
		return sym.Async
	}
	if id, ok := callee.(*ast.IdentExpr); ok {
		if t, ok := c.lookupLocal(id.Name); ok && t.Func != nil {
			return t.Func.Async
		}
	}
	return false
}

func (c *checker) recordCallRef(node ast.Node, mode callMode, sig *ast.Signature, sym *Symbol, res TypeInfo, hasRes bool) {
	r := Ref{Kind: RefCall, Mode: refCallModeOf(mode), Sig: sig}
	if sym != nil {
		r.Target = sym.ID
		r.HasTarget = true
		r.TargetSpan = NameSpanOf(sym)
	}
	r.Result = res
	r.HasResult = hasRes
	c.recordRef(node, r)
}

// classifyCallee classifies a callee signature type in the callee's
// declaration context (V1 SourceType.File), falling back to the
// caller context for local func values without a symbol.
func (c *checker) classifyCallee(sym *Symbol, dt ast.DomainType) TypeInfo {
	if sym != nil && sym.FileID != 0 {
		return c.classifyInFile(sym.FileID, dt)
	}
	return c.classify(dt)
}

func (c *checker) checkCallNode(node ast.Node, callee ast.Expr, args []ast.Expr, span contract.Span, mode callMode) TypeInfo {
	sig, calleeSym, unchecked := c.callSignature(callee, span)
	if calleeSym != nil {
		name := calleeSym.ID.Name
		if id, ok := callee.(*ast.IdentExpr); ok {
			name = id.Name
		} else if sel, ok := callee.(*ast.MemberExpr); ok {
			name = sel.Name
		}
		c.checkSymbolPlatform(calleeSym, name, span)
	}
	// Call-mode gate (V1 acceptCallMode): start/wait require an async
	// callee; expression calls require a sync callee with a result;
	// plain statement calls require sync or an async context.
	modeOK := true
	if !unchecked && sig != nil && !c.acceptCallMode(mode, c.calleeIsAsync(callee, sig, calleeSym), sig.Result != nil) {
		modeOK = false
		c.diag(contract.RuleSemaBadOperand, span, "call mode %s not allowed here", callModeName(mode))
	}
	// Out-var declarations (V1 validCallOutputs): no duplicate out
	// names within one call and no redeclaration of an existing local.
	seenOut := map[string]bool{}
	defineOut := func(out *ast.OutVarArgExpr, t TypeInfo) {
		if seenOut[out.Name] {
			c.diag(contract.RuleSemaOutArg, out.Span(), "duplicate out var %s in call", out.Name)
			return
		}
		seenOut[out.Name] = true
		// V1 validCallOutputs checks only the current scope's Values:
		// shadowing an outer-scope local in an inner block is legal.
		if len(c.scopes) > 0 {
			if _, exists := c.scopes[len(c.scopes)-1][out.Name]; exists {
				c.diag(contract.RuleSemaOutArg, out.Span(), "out var %s redeclares an existing local", out.Name)
			}
		}
		c.define(out.Name, t)
		if c.exprTypes != nil {
			c.exprTypes[out] = t
		}
	}
	if unchecked || sig == nil || !modeOK {
		// Still check argument expressions; out args define locals.
		for _, a := range args {
			if out, ok := a.(*ast.OutVarArgExpr); ok {
				defineOut(out, TypeInfo{Class: ClassUnknown})
			} else {
				c.checkExpr(a)
			}
		}
		c.recordCallRef(node, mode, sig, calleeSym, TypeInfo{}, false)
		return TypeInfo{Class: ClassUnknown}
	}
	params := sig.Params
	if len(args) > len(params) {
		c.diag(contract.RuleSemaArityMismatch, span, "too many arguments: got %d want at most %d", len(args), len(params))
	}
	if len(args) < len(params) {
		for _, missing := range params[len(args):] {
			if missing.Default == nil {
				c.diag(contract.RuleSemaArityMismatch, span, "missing argument for parameter %s", missing.Name)
				break
			}
		}
	}
	for i, a := range args {
		if i >= len(params) {
			c.checkExpr(a)
			continue
		}
		prm := params[i]
		want := c.classifyCallee(calleeSym, prm.Type)
		if out, ok := a.(*ast.OutVarArgExpr); ok {
			if !prm.Out {
				c.diag(contract.RuleSemaOutArg, a.Span(), "out var argument for non-out parameter %s", prm.Name)
			}
			defineOut(out, want)
			continue
		}
		if prm.Out {
			c.diag(contract.RuleSemaOutArg, a.Span(), "parameter %s requires an out var argument", prm.Name)
			c.checkExpr(a)
			continue
		}
		got := c.checkExprExpected(a, want)
		if builtinListObjectTuple(calleeSym, want, got) {
			continue
		}
		if !c.ix.StrictAssignable(got, want) {
			c.diag(contract.RuleSemaTypeMismatch, a.Span(), "argument %s: cannot pass %s as %s", prm.Name, typeName(got), typeName(want))
		}
	}
	if sig.Result != nil {
		res := c.classifyCallee(calleeSym, *sig.Result)
		if fam, ok := collectionCtorFamily(calleeSym); ok {
			res.CtorFamily = fam
		}
		c.recordCallRef(node, mode, sig, calleeSym, res, true)
		return res
	}
	c.recordCallRef(node, mode, sig, calleeSym, voidInfo, false)
	return voidInfo
}

func callModeName(m callMode) string {
	switch m {
	case callStartMode:
		return "start"
	case callWaitMode:
		return "wait"
	case callExprMode:
		return "expression"
	default:
		return "statement"
	}
}

// collectionCtorFamily reports the family when callee is the stock
// List.New/Map.New builtin constructor (V1 collectionConstructorFits).
func collectionCtorFamily(sym *Symbol) (ast.GenericFamily, bool) {
	if sym == nil || sym.ID.Kind != KindFunc || sym.ID.Name != "New" {
		return ast.FamilyNone, false
	}
	switch sym.ID.Tier {
	case TierLib, TierEditor, TierMirror:
	default:
		return ast.FamilyNone, false
	}
	switch {
	case strings.HasSuffix(sym.ID.Module, "List.fcc"):
		return ast.FamilyList, true
	case strings.HasSuffix(sym.ID.Module, "Map.fcc"):
		return ast.FamilyMap, true
	}
	return ast.FamilyNone, false
}

// builtinListObjectTuple mirrors V1 callArgumentAssignable: a
// builtin (lib/editor/mirror) callable taking List<object>
// accepts a tuple value (its wire shape is the erased list).
func builtinListObjectTuple(calleeSym *Symbol, want, got TypeInfo) bool {
	if calleeSym == nil {
		return false
	}
	switch calleeSym.ID.Tier {
	case TierLib, TierEditor, TierMirror:
	default:
		return false
	}
	if want.Class != ClassGeneric || want.Family != ast.FamilyList || len(want.Args) != 1 {
		return false
	}
	if !isObjectTop(want.Args[0]) {
		return false
	}
	return got.Symbol != nil && got.Symbol.ID.Kind == KindTuple
}

// callSignature resolves the callee to a signature. unchecked=true
// means the call is accepted without arg-type checking (mirror-only
// callables, method calls on unmodeled receivers, unknown callees
// already diagnosed elsewhere).
func (c *checker) callSignature(callee ast.Expr, span contract.Span) (*ast.Signature, *Symbol, bool) {
	switch cal := callee.(type) {
	case *ast.IdentExpr:
		if t, ok := c.lookupLocal(cal.Name); ok {
			// Record the callee type: lower/emit need it for
			// func-value call naming and typing.
			if c.exprTypes != nil {
				c.exprTypes[cal] = t
			}
			if t.Class == ClassFunc && t.Func != nil {
				return &t.Func.Sig, nil, false
			}
			return nil, nil, true
		}
		if c.fields != nil {
			if ft, ok := c.fields[cal.Name]; ok {
				if c.exprTypes != nil {
					c.exprTypes[cal] = ft
				}
				return nil, nil, true
			}
		}
		res := c.ix.ResolveCallable(c.fid(), "", cal.Name)
		if res.Ambiguous {
			c.diag(contract.RuleSemaAmbiguousName, span, "ambiguous call to %s", cal.Name)
			return nil, nil, true
		}
		if !res.Found {
			c.diag(contract.RuleSemaUnresolvedName, span, "unresolved call %s", cal.Name)
			return nil, nil, true
		}
		if res.Symbol.Sig == nil {
			return nil, res.Symbol, true // mirror-only callable: no signature known
		}
		return res.Symbol.Sig, res.Symbol, false
	case *ast.MemberExpr:
		// Module-qualified call: Game.Func(...)
		if id, ok := cal.Object.(*ast.IdentExpr); ok {
			if _, isAlias := c.ix.importByAlias(c.fid(), id.Name); isAlias {
				res := c.ix.ResolveCallable(c.fid(), id.Name, cal.Name)
				if res.Ambiguous {
					c.diag(contract.RuleSemaAmbiguousName, span, "ambiguous call to %s", cal.Name)
					return nil, nil, true
				}
				if res.Found && res.Symbol.Sig != nil {
					return res.Symbol.Sig, res.Symbol, false
				}
				if res.Found {
					return nil, res.Symbol, true
				}
				return nil, nil, true // unresolved module member: args still checked by caller
			}
		}
		if sig, sym, ok := c.genericGraphFunc(cal); ok {
			// Record receiver-chain types/refs even though resolution
			// succeeded syntactically: lower/emit need the index/
			// member object types (e.g. ents[i]<G>.M()).
			c.checkExpr(cal.Object)
			return sig, sym, false
		}
		if sig, sym, ok := c.methodSignature(cal); ok {
			c.checkExpr(cal.Object)
			return sig, sym, false
		}
		c.checkExpr(cal.Object)
		return nil, nil, true
	case *ast.GenericPostfixExpr:
		c.checkExpr(cal.Object)
		if id, ok := cal.Object.(*ast.IdentExpr); ok {
			res := c.ix.ResolveCallable(c.fid(), "", id.Name)
			if res.Found && res.Symbol.Sig != nil {
				return res.Symbol.Sig, res.Symbol, false
			}
			if res.Ambiguous {
				c.diag(contract.RuleSemaAmbiguousName, span, "ambiguous call to %s", id.Name)
			}
		}
		return nil, nil, true
	case *ast.ParenExpr:
		return c.callSignature(cal.Value, span)
	default:
		c.checkExpr(callee)
		return nil, nil, true
	}
}

// genericGraphFunc resolves `recv<Type>.Func(...)` callees: the
// outermost generic argument names the target graph, directly or via
// import alias (V1 projectSelector path).
func (c *checker) genericGraphFunc(m *ast.MemberExpr) (*ast.Signature, *Symbol, bool) {
	gp, ok := m.Object.(*ast.GenericPostfixExpr)
	if !ok || len(gp.Args) == 0 {
		return nil, nil, false
	}
	arg := gp.Args[0]
	var gsym *Symbol
	// Import alias wins over ambient same-name resolution (V1
	// projectSelector): `player<HudRebirth>` with HudRebirth an import
	// alias must not resolve to an unrelated same-named graph.
	if g, ok := c.ix.graphOfAlias(c.fid(), arg.Type.Name); ok && arg.Qualifier == "" {
		gsym = g
	} else if arg.Qualifier != "" {
		if res := c.ix.ResolveType(c.fid(), arg.Qualifier, arg.Type.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindGraph {
			gsym = res.Symbol
		}
	} else if res := c.ix.ResolveType(c.fid(), "", arg.Type.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindGraph {
		gsym = res.Symbol
	} else if g, ok := c.ix.graphNamed(arg.Type.Name); ok {
		gsym = g
	}
	if gsym == nil {
		return nil, nil, false
	}
	for _, s := range c.ix.byOwnerName[ownerKey{module: gsym.ID.Module, owner: gsym.ID.Name, name: m.Name}] {
		if s.ID.Kind == KindFunc {
			if s.Sig != nil {
				return s.Sig, s, true
			}
			return nil, s, true
		}
	}
	return nil, nil, false
}

func (c *checker) methodSignature(m *ast.MemberExpr) (*ast.Signature, *Symbol, bool) {
	id, ok := m.Object.(*ast.IdentExpr)
	if !ok {
		return nil, nil, false
	}
	// Graph-qualified call: GraphName.Func(...)
	if res := c.ix.ResolveType(c.fid(), "", id.Name); res.Found && res.Symbol.ID.Kind == KindGraph {
		for _, s := range c.ix.byOwnerName[ownerKey{module: res.Symbol.ID.Module, owner: res.Symbol.ID.Name, name: m.Name}] {
			if s.ID.Kind == KindFunc {
				if s.Sig != nil {
					return s.Sig, s, true
				}
				return nil, s, true
			}
		}
	}
	// Instance method on a typed local/field.
	var objT TypeInfo
	var found bool
	if t, ok := c.lookupLocal(id.Name); ok {
		objT, found = t, true
	} else if c.fields != nil {
		objT, found = c.fields[id.Name]
	}
	if found && objT.Symbol != nil {
		for _, s := range c.ix.byOwnerName[ownerKey{module: objT.Symbol.ID.Module, owner: objT.Symbol.ID.Name, name: m.Name}] {
			if s.ID.Kind == KindFunc {
				if s.Sig != nil {
					return s.Sig, s, true
				}
				return nil, s, true
			}
		}
	}
	return nil, nil, false
}
