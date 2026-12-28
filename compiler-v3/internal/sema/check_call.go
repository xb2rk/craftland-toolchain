package sema

import (
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
)

func (c *checker) checkBinaryMode(op ast.BinaryOp, span contract.Span, left, right ast.Expr, allowInt64 bool) TypeInfo {
	lt := c.checkExpr(left)
	rt := c.checkExpr(right)
	return c.checkBinaryOperands(op, span, lt, rt, allowInt64)
}

func isArithmeticOp(op ast.BinaryOp) bool {
	switch op {
	case ast.OpAdd, ast.OpSub, ast.OpMul, ast.OpDiv, ast.OpMod:
		return true
	}
	return false
}

func isStringScalar(t TypeInfo) bool {
	return t.Builtin == dialect.BuiltinString || (t.Class == ClassScalar && t.Scalar == dialect.ScalarString)
}

func isBoolScalar(t TypeInfo) bool {
	return t.Builtin == dialect.BuiltinBool || (t.Class == ClassScalar && t.Scalar == dialect.ScalarBool)
}

func isIntScalar(t TypeInfo) bool {
	return t.Builtin == dialect.BuiltinInt
}

// numberScalarType mirrors V1 numberType spellings for vector
// scalar operands: int, float, Number. The Number define may arrive
// as an alias union (Builtin unset), so DomainOf counts too.
func numberScalarType(t TypeInfo) bool {
	switch t.Builtin {
	case dialect.BuiltinInt, dialect.BuiltinFloat, dialect.BuiltinNumber:
		return true
	}
	switch DomainOf(t) {
	case DomainInt, DomainFloat, DomainNumber:
		return true
	}
	return false
}

func canOrder(t TypeInfo) bool {
	if t.Class == ClassScalar && t.Scalar == dialect.ScalarNil {
		return true
	}
	switch DomainOf(t) {
	case DomainInt, DomainInt64, DomainFloat, DomainNumber, DomainBigFloat:
		return true
	}
	return false
}

func (c *checker) checkCast(v *ast.CastExpr) TypeInfo {
	src := c.checkExpr(v.Value)
	target := c.classify(v.Type)
	if target.Class == ClassUnknown {
		c.diag(contract.RuleSemaUnresolvedName, v.Type.Span_, "unknown cast target %s", v.Type.Type.Name)
		return target
	}
	// Casting to a tuple type is allowed only from object or
	// List<object> (V1 tupleCastAllowed, D-5).
	if target.Symbol != nil && target.Symbol.ID.Kind == KindTuple {
		allowed := isObjectTop(src) ||
			(src.Class == ClassGeneric && src.Family == ast.FamilyList && len(src.Args) == 1 && isObjectTop(src.Args[0]))
		if !allowed {
			c.diag(contract.RuleSemaTypeMismatch, v.Span_, "cannot cast %s to tuple type", typeName(src))
		}
	}
	return target
}

func (c *checker) checkMember(v *ast.MemberExpr) TypeInfo {
	// Module-qualified type access: Game.E (then .A chains onto it).
	if id, ok := v.Object.(*ast.IdentExpr); ok {
		if imp, isAlias := c.ix.importByAlias(c.fid(), id.Name); isAlias {
			// Alias-qualified graph field (Res.Prefab, Notify.STYLE_X):
			// record the typed fact so emit can lower GetGraphProperty
			// without re-resolving the alias.
			c.recordAliasGraphFieldFact(v, imp)
			// Alias-qualified event value (GraphAlias.OnShowDialog).
			if res := c.ix.ResolveCallable(c.fid(), id.Name, v.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindEvent {
				c.recordEventRef(v, res.Symbol)
				return c.classify(builtinTypeRef(dialect.BuiltinEventID))
			}
			// Graph field wins over a same-named type in the aliased
			// module (Res.Tooltip is both a component and a Res graph
			// field; in value position it denotes the field — the
			// fact recorded above). Type-name values fall through.
			if ft, found := c.aliasGraphFieldType(imp, v.Name); found {
				return ft
			}
			if res := c.ix.ResolveType(c.fid(), id.Name, v.Name); res.Found {
				if res.Symbol != nil && res.Symbol.ID.Kind == KindGraph {
					c.recordRef(v, Ref{Kind: RefGraphRef, Module: res.Symbol.ID.Module, Graph: res.Symbol.ID.Name})
				} else if res.Symbol != nil {
					c.recordRef(v, Ref{Kind: RefTypeName, Module: res.Symbol.ID.Module, Graph: res.Symbol.ID.Name})
				}
				return c.classify(ast.DomainType{Qualifier: id.Name, Type: ast.TypeRef{Name: v.Name}})
			}
			// Graph field/func of the aliased graph (Config.Spots): the
			// member is a field, not a type in that module.
			if g, ok := c.ix.graphOfAlias(c.fid(), id.Name); ok {
				if ft, found := c.graphMemberType(g, v.Name); found {
					if fsym, ok2 := c.graphMemberSymbol(g, v.Name); ok2 && fsym.ID.Kind == KindFunc {
						c.recordRef(v, Ref{Kind: RefFuncValue, Module: g.ID.Module, Graph: g.ID.Name, FuncName: v.Name, Span: NameSpanOf(fsym)})
					}
					return ft
				}
			}
			// Editor/lib alias graphs (Res.Sprite) are not reachable via
			// graphOfAlias: recover the field type from the same symbol
			// scan that recorded the RefGraphField fact.
			if ft, found := c.aliasGraphFieldType(imp, v.Name); found {
				return ft
			}
			return TypeInfo{Class: ClassUnknown}
		}
		// Qualified event value: Qual.Event (V1 bindEvent qualifier path).
		if res := c.ix.ResolveCallable(c.fid(), id.Name, v.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindEvent {
			c.recordEventRef(v, res.Symbol)
			return c.classify(builtinTypeRef(dialect.BuiltinEventID))
		}
		// Enum member: Object is a type name resolving to an enum.
		typeRes := c.ix.ResolveType(c.fid(), "", id.Name)
		if typeRes.Found && typeRes.Symbol != nil && typeRes.Symbol.ID.Kind == KindEnum {
			for _, m := range typeRes.Symbol.EnumMembers {
				if m.Name == v.Name {
					c.recordEnumRef(v, typeRes.Symbol, v.Name)
					return c.classify(ast.DomainType{Type: ast.TypeRef{Name: id.Name}})
				}
			}
			c.diag(contract.RuleSemaUnresolvedName, v.Span_, "enum %s has no member %s", id.Name, v.Name)
			return TypeInfo{Class: ClassUnknown}
		}
		if t, ok := c.lookupLocal(id.Name); ok {
			// Record the object type for lowering: this IdentExpr node
			// is never revisited through checkExpr on these paths.
			if c.exprTypes != nil {
				c.exprTypes[v.Object] = t
			}
			c.recordRef(v.Object, Ref{Kind: RefLocalSlot})
			if t.Symbol != nil {
				if ft, found := c.fieldTypeOf(t.Symbol, v.Name); found {
					if t.Symbol.ID.Kind == KindTuple || t.Symbol.ID.Kind == KindComponent || t.Symbol.ID.Kind == KindGraph {
						c.recordGenericMemberRef(v, t.Symbol)
					}
					return ft
				}
			}
		}
		if c.fields != nil {
			if t, ok := c.fields[id.Name]; ok {
				if c.exprTypes != nil {
					c.exprTypes[v.Object] = t
				}
				c.recordRef(v.Object, Ref{Kind: RefSelfField, Span: selfFieldSpan(c.graph, id.Name)})
				if t.Symbol != nil {
					if ft, found := c.fieldTypeOf(t.Symbol, v.Name); found {
						if t.Symbol.ID.Kind == KindTuple || t.Symbol.ID.Kind == KindComponent || t.Symbol.ID.Kind == KindGraph {
							c.recordGenericMemberRef(v, t.Symbol)
						}
						return ft
					}
				}
			}
		}
		if typeRes.Found && typeRes.Symbol != nil {
			// Graph-typed owner: OtherGraph.Field / OtherGraph.Func()
			if typeRes.Symbol.ID.Kind == KindGraph {
				if ft, found := c.graphMemberType(typeRes.Symbol, v.Name); found {
					if fsym, ok := c.graphMemberSymbol(typeRes.Symbol, v.Name); ok && fsym.ID.Kind == KindFunc {
						c.recordRef(v, Ref{Kind: RefFuncValue, Module: typeRes.Symbol.ID.Module, Graph: typeRes.Symbol.ID.Name, FuncName: v.Name, Span: NameSpanOf(fsym)})
					} else if ok && fsym.ID.Kind == KindField {
						c.recordRef(v, Ref{Kind: RefGraphField, Graph: typeRes.Symbol.ID.Name, Module: typeRes.Symbol.ID.Module, Span: NameSpanOf(fsym)})
					}
					return ft
				}
			}
			// Static property access on a component/tuple type name
			// (Transform.Position, SkyBox.LightColor) yields a Property
			// handle, not the field value type (V1 bindPropertyValue
			// static path; V2 expr.go:137-142).
			if typeRes.Symbol.ID.Kind == KindComponent {
				if _, found := c.fieldTypeOf(typeRes.Symbol, v.Name); found {
					c.recordRef(v, c.propertyRef(typeRes.Symbol.ID.Name, v.Name, RefPropertyValue))
					return c.classify(ast.DomainType{Type: ast.TypeRef{Name: "Property"}})
				}
			}
		}
	}
	// Three-part qualified enum: Qual.Enum.Member (e.g.
	// Camera.CameraTransitionType.Smooth).
	if inner, ok := v.Object.(*ast.MemberExpr); ok {
		if head, ok := inner.Object.(*ast.IdentExpr); ok {
			if res := c.ix.ResolveType(c.fid(), head.Name, inner.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindEnum {
				for _, m := range res.Symbol.EnumMembers {
					if m.Name == v.Name {
						c.recordEnumRef(v, res.Symbol, v.Name)
						return c.classify(ast.DomainType{Type: ast.TypeRef{Name: inner.Name}})
					}
				}
				c.diag(contract.RuleSemaUnresolvedName, v.Span_, "enum %s has no member %s", inner.Name, v.Name)
				return TypeInfo{Class: ClassUnknown}
			}
			if res := c.ix.ResolveType(c.fid(), head.Name, inner.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindComponent {
				if _, found := c.fieldTypeOf(res.Symbol, v.Name); found {
					c.recordRef(v, c.propertyRef(res.Symbol.ID.Name, v.Name, RefPropertyValue))
					return c.classify(ast.DomainType{Type: ast.TypeRef{Name: "Property"}})
				}
			}
		}
	}
	objT := c.checkExpr(v.Object)
	if objT.Symbol != nil {
		if ft, found := c.fieldTypeOf(objT.Symbol, v.Name); found {
			if objT.Symbol.ID.Kind == KindTuple || objT.Symbol.ID.Kind == KindComponent || objT.Symbol.ID.Kind == KindGraph {
				c.recordGenericMemberRef(v, objT.Symbol)
			}
			return ft
		}
	}
	// Tuple element member: obj.Field where obj type is a tuple.
	if objT.Symbol != nil && objT.Symbol.ID.Kind == KindTuple {
		if ft, found := c.fieldTypeOf(objT.Symbol, v.Name); found {
			c.recordGenericMemberRef(v, objT.Symbol)
			return ft
		}
	}
	// Entity-generic receiver: recv<Comp>.Prop — the component symbol
	// rides on the generic argument, not on the entity TypeInfo.
	if objT.Class == ClassGeneric && objT.Family == ast.FamilyEntity && len(objT.Args) > 0 {
		sym := objT.Args[0].Symbol
		if sym != nil {
			if ft, found := c.fieldTypeOf(sym, v.Name); found {
				c.recordGenericMemberRef(v, sym)
				return ft
			}
		}
		// The generic arg may have resolved to an unrelated same-named
		// editor/mirror symbol while the written name is an import
		// alias for a graph (player<Bag>.Bag_BottomList).
		if g, ok := c.ix.graphOfAlias(c.fid(), objT.Args[0].Name); ok && (sym == nil || g.ID != sym.ID) {
			if ft, found := c.fieldTypeOf(g, v.Name); found {
				c.recordGenericMemberRef(v, g)
				return ft
			}
		}
		// Builtin component property (Transform.Position): the mirror
		// component carries the prop ID but no declared type here, so
		// fieldTypeOf misses; the baked ID is still the resolution.
		if pid, ok := c.ix.resolvePropID(objT.Args[0].Name, v.Name); ok {
			c.recordRef(v, Ref{Kind: RefPropertyRead, Component: objT.Args[0].Name, ID: pid, HasID: true})
			return TypeInfo{Class: ClassUnknown}
		}
	}
	// Syntactic postfix fallback: recv<Comp>.Prop where recv is a bare
	// entity (not entity<...>), so the generic-postfix type retarget
	// above never produced an entity-generic objT. Resolve through the
	// written generic argument directly (same precedence as the
	// entity-generic branch: alias graph, declared symbol, prop ID).
	if gp, ok := v.Object.(*ast.GenericPostfixExpr); ok && len(gp.Args) == 1 {
		arg := gp.Args[0]
		argName := arg.Type.Name
		if arg.Qualifier == "" {
			if g, ok2 := c.ix.graphOfAlias(c.fid(), argName); ok2 {
				if ft, found := c.fieldTypeOf(g, v.Name); found {
					c.recordGenericMemberRef(v, g)
					return ft
				}
			}
		}
		if res := c.ix.ResolveType(c.fid(), arg.Qualifier, argName); res.Found && res.Symbol != nil {
			if ft, found := c.fieldTypeOf(res.Symbol, v.Name); found {
				c.recordGenericMemberRef(v, res.Symbol)
				return ft
			}
		}
		if pid, ok2 := c.ix.resolvePropID(argName, v.Name); ok2 {
			c.recordRef(v, Ref{Kind: RefPropertyRead, Component: argName, ID: pid, HasID: true})
			return TypeInfo{Class: ClassUnknown}
		}
	}
	// Vector axis read on a typed vector value: obj.X/Y/Z.
	if ax, ok := vectorAxisOf(objT, v.Name); ok {
		c.recordRef(v, Ref{Kind: RefVectorAxis, VectorHead: objT.Builtin, Axis: ax})
		info, _ := builtinScalarInfo(dialect.BuiltinFloat)
		return info
	}
	// Unknown members on entity/editor values are not modeled in
	// this slice; accepting them here keeps the corpus gate at
	// zero false positives while member resolution is completed.
	return TypeInfo{Class: ClassUnknown}
}

func (c *checker) fieldTypeOf(sym *Symbol, name string) (TypeInfo, bool) {
	for _, f := range c.ix.mergedFields(sym) {
		if f.Name == name {
			if f.Type != nil {
				return c.classifyInFile(sym.FileID, *f.Type), true
			}
			if f.Init != nil {
				// Field init was already checked at its declaration;
				// here we only need its type (no re-checking, to avoid
				// duplicate diagnostics and init-reference recursion).
				return c.inferredInitType(sym, f.Init)
			}
			return TypeInfo{Class: ClassUnknown}, true
		}
	}
	// Graph fields live as KindField symbols owned by the graph.
	if sym.ID.Kind == KindGraph {
		return c.graphMemberType(sym, name)
	}
	return TypeInfo{}, false
}

// inferredInitType classifies a field initializer's type without
// re-checking it: explicit composite type annotations and literals
// classify directly in the declaring file's context.
func (c *checker) inferredInitType(sym *Symbol, init ast.Expr) (TypeInfo, bool) {
	switch v := init.(type) {
	case *ast.MapLitExpr:
		if v.Type != nil {
			return c.classifyInFile(sym.FileID, *v.Type), true
		}
	case *ast.ListLitExpr:
		if v.Type != nil {
			return c.classifyInFile(sym.FileID, *v.Type), true
		}
	case *ast.TupleLitExpr:
		return c.classifyInFile(sym.FileID, ast.DomainType{Qualifier: v.Qualifier, Type: ast.TypeRef{Kind: ast.TypeNamed, Name: v.Name}}), true
	case *ast.VectorLitExpr:
		return c.classifyInFile(sym.FileID, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: v.Head}}), true
	case *ast.LiteralExpr:
		return literalType(v), true
	case *ast.ParenExpr:
		return c.inferredInitType(sym, v.Value)
	}
	return TypeInfo{Class: ClassUnknown}, true
}

func (c *checker) graphMemberType(graph *Symbol, name string) (TypeInfo, bool) {
	for _, s := range c.ix.byOwnerName[ownerKey{module: graph.ID.Module, owner: graph.ID.Name, name: name}] {
		if s.ID.Kind == KindField {
			if s.Domain != nil {
				return c.classifyInFile(s.FileID, *s.Domain), true
			}
			if s.Init != nil {
				return c.inferredInitType(s, s.Init)
			}
			return TypeInfo{Class: ClassUnknown}, true
		}
		if s.ID.Kind == KindFunc {
			return TypeInfo{Class: ClassFunc, Name: name}, true
		}
	}
	return TypeInfo{}, false
}

func (c *checker) classifyInFile(fid contract.FileID, dt ast.DomainType) TypeInfo {
	if _, ok := c.ix.File(fid); ok && fid != 0 {
		saved := c.file
		if fi, ok := c.ix.File(fid); ok {
			c.file = fi
		}
		t := c.ix.Classify(fid, dt)
		c.file = saved
		return t
	}
	return c.classify(dt)
}

func (c *checker) checkListLit(v *ast.ListLitExpr) TypeInfo {
	var elemType TypeInfo
	hasElem := false
	if v.Type != nil {
		gt := c.classify(*v.Type)
		if gt.Class == ClassUnknown {
			c.diag(contract.RuleSemaUnresolvedName, v.Type.Span_, "unknown list type %s", v.Type.Type.Name)
		} else if gt.Class == ClassGeneric && len(gt.Args) > 0 {
			elemType = gt.Args[0]
			hasElem = true
		}
	}
	for _, el := range v.Elems {
		var et TypeInfo
		if hasElem {
			et = c.checkExprExpected(el, elemType)
			if !c.ix.strictIn(et, elemType, true) {
				c.diag(contract.RuleSemaTypeMismatch, el.Span(), "list element type mismatch")
			}
		} else {
			et = c.checkExpr(el)
			elemType = et
			hasElem = true
		}
	}
	if v.Type != nil {
		return c.classify(*v.Type)
	}
	return TypeInfo{Class: ClassGeneric, Family: ast.FamilyList, Args: []TypeInfo{elemType}}
}

func (c *checker) checkMapLit(v *ast.MapLitExpr) TypeInfo {
	var keyT, valT TypeInfo
	hasKV := false
	if v.Type != nil {
		gt := c.classify(*v.Type)
		if gt.Class == ClassUnknown {
			c.diag(contract.RuleSemaUnresolvedName, v.Type.Span_, "unknown map type %s", v.Type.Type.Name)
		} else if gt.Class == ClassGeneric && len(gt.Args) > 1 {
			keyT, valT, hasKV = gt.Args[0], gt.Args[1], true
		}
	}
	for _, item := range v.Items {
		var kt, vt TypeInfo
		if hasKV {
			kt = c.checkExprExpected(item.Key, keyT)
			vt = c.checkExprExpected(item.Value, valT)
			if !c.ix.strictIn(kt, keyT, true) || !c.ix.strictIn(vt, valT, true) {
				c.diag(contract.RuleSemaTypeMismatch, item.Span_, "map entry type mismatch")
			}
		} else {
			kt = c.checkExpr(item.Key)
			vt = c.checkExpr(item.Value)
			_ = kt
			_ = vt
		}
	}
	if v.Type != nil {
		return c.classify(*v.Type)
	}
	return TypeInfo{Class: ClassGeneric, Family: ast.FamilyMap}
}

func (c *checker) checkTupleLit(v *ast.TupleLitExpr) TypeInfo {
	res := c.ix.ResolveType(c.fid(), v.Qualifier, v.Name)
	var sym *Symbol
	if res.Found {
		sym = res.Symbol
	} else {
		c.diag(contract.RuleSemaUnresolvedName, v.Span_, "unknown tuple type %s", v.Name)
	}
	for _, f := range v.Fields {
		if sym == nil {
			c.checkExpr(f.Value)
			continue
		}
		var vt TypeInfo
		checkedWithExpect := false
		found := false
		for _, decl := range c.ix.mergedFields(sym) {
			if decl.Name == f.Name {
				found = true
				if decl.Type != nil {
					want := c.classifyInFile(sym.FileID, *decl.Type)
					vt = c.checkExprExpected(f.Value, want)
					checkedWithExpect = true
					if !c.ix.StrictAssignable(vt, want) {
						c.diag(contract.RuleSemaTypeMismatch, f.Value.Span(), "field %s type mismatch", f.Name)
					}
				}
				break
			}
		}
		if !checkedWithExpect {
			vt = c.checkExpr(f.Value)
		}
		_ = vt
		if !found {
			c.diag(contract.RuleSemaUnresolvedName, f.Span_, "type %s has no field %s", v.Name, f.Name)
		}
	}
	// Typed identity at construction (same boundary rule as vector
	// literals): the written spelling resolves once via dialect.
	bt, _ := dialect.BuiltinByName(v.Name)
	if sym != nil {
		return TypeInfo{Class: ClassNamed, Name: v.Name, Symbol: sym, Builtin: bt}
	}
	return TypeInfo{Class: ClassNamed, Name: v.Name, Builtin: bt}
}

func (c *checker) checkAnonFunc(fn *ast.AnonFuncExpr) {
	c.checkSigTypes(fn.Sig, fn.Span_)
	if fn.Async && fn.Sig.Result != nil {
		c.diag(contract.RuleSemaReturnMismatch, fn.Span_, "async func must not declare a result")
	}
	c.pushScope()
	for _, p := range fn.Sig.Params {
		c.define(p.Name, c.classify(p.Type))
	}
	savedResult, savedLoop, savedAsync := c.funcResult, c.inLoop, c.asyncCtx
	c.funcResult = fn.Sig.Result
	c.inLoop = 0
	c.asyncCtx = fn.Async
	c.checkBlock(fn.Body)
	c.funcResult, c.inLoop, c.asyncCtx = savedResult, savedLoop, savedAsync
	c.popScope()
	if fn.Sig.Result != nil && !blockHasValueReturn(fn.Body) {
		c.diag(contract.RuleSemaReturnMismatch, fn.Span_, "anonymous function may finish without returning")
	}
}

// --- calls ---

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
