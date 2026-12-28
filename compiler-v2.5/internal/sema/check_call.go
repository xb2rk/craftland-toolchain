package sema

import (
	"strconv"
	"strings"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/dialect"
	"craftland/compiler-v2.5/internal/frontend/ast"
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
// scalar operands: int, float, Number.
func numberScalarType(t TypeInfo) bool {
	switch t.Builtin {
	case dialect.BuiltinInt, dialect.BuiltinFloat, dialect.BuiltinNumber:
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
	// Casting to a tuple type from a non-object scalar is invalid
	// (V1 V-03 lesson); object/List sources remain allowed.
	if target.Symbol != nil && target.Symbol.ID.Kind == KindTuple {
		if src.Class == ClassScalar && !isObjectTop(src) {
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
			if res := c.ix.ResolveType(c.fid(), id.Name, v.Name); res.Found {
				return c.classify(ast.DomainType{Qualifier: id.Name, Type: ast.TypeRef{Name: v.Name}})
			}
			// Graph field of the aliased graph (Config.Spots): the
			// member is a field, not a type in that module.
			if g, ok := c.ix.graphOfAlias(c.fid(), id.Name); ok {
				if ft, found := c.graphMemberType(g, v.Name); found {
					return ft
				}
			}
			return TypeInfo{Class: ClassUnknown}
		}
		// Enum member: Object is a type name resolving to an enum.
		typeRes := c.ix.ResolveType(c.fid(), "", id.Name)
		if typeRes.Found && typeRes.Symbol != nil && typeRes.Symbol.ID.Kind == KindEnum {
			for _, m := range typeRes.Symbol.EnumMembers {
				if m.Name == v.Name {
					c.recordEnumMemberFact(v, typeRes.Symbol, v.Name)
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
			if t.Symbol != nil {
				if ft, found := c.fieldTypeOf(t.Symbol, v.Name); found {
					return ft
				}
			}
		}
		if c.fields != nil {
			if t, ok := c.fields[id.Name]; ok {
				if c.exprTypes != nil {
					c.exprTypes[v.Object] = t
				}
				if t.Symbol != nil {
					if ft, found := c.fieldTypeOf(t.Symbol, v.Name); found {
						return ft
					}
				}
			}
		}
		if typeRes.Found && typeRes.Symbol != nil {
			// Graph-typed owner: OtherGraph.Field / OtherGraph.Func()
			if typeRes.Symbol.ID.Kind == KindGraph {
				if ft, found := c.graphMemberType(typeRes.Symbol, v.Name); found {
					if fsym, ok := c.graphMemberSymbol(typeRes.Symbol, v.Name); ok && fsym.ID.Kind == KindField {
						if c.memberFacts != nil {
							c.memberFacts[v] = MemberFact{
								Kind:        MemberFactGraphField,
								Graph:       typeRes.Symbol.ID.Name,
								GraphModule: typeRes.Symbol.ID.Module,
								FieldSpan:   fsym.Span,
							}
						}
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
					if c.memberFacts != nil {
						c.memberFacts[v] = c.propertyFact(typeRes.Symbol.ID.Name, v.Name, MemberFactPropertyValue)
					}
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
						c.recordEnumMemberFact(v, res.Symbol, v.Name)
						return c.classify(ast.DomainType{Type: ast.TypeRef{Name: inner.Name}})
					}
				}
				c.diag(contract.RuleSemaUnresolvedName, v.Span_, "enum %s has no member %s", inner.Name, v.Name)
				return TypeInfo{Class: ClassUnknown}
			}
			if res := c.ix.ResolveType(c.fid(), head.Name, inner.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindComponent {
				if _, found := c.fieldTypeOf(res.Symbol, v.Name); found {
					if c.memberFacts != nil {
						c.memberFacts[v] = c.propertyFact(res.Symbol.ID.Name, v.Name, MemberFactPropertyValue)
					}
					return c.classify(ast.DomainType{Type: ast.TypeRef{Name: "Property"}})
				}
			}
		}
	}
	objT := c.checkExpr(v.Object)
	if objT.Symbol != nil {
		if ft, found := c.fieldTypeOf(objT.Symbol, v.Name); found {
			if objT.Symbol.ID.Kind == KindTuple {
				c.recordGenericMemberFact(v, objT.Symbol)
			}
			return ft
		}
	}
	// Entity-generic receiver: recv<Comp>.Prop — the component symbol
	// rides on the generic argument, not on the entity TypeInfo.
	if objT.Class == ClassGeneric && objT.Family == ast.FamilyEntity && len(objT.Args) > 0 {
		sym := objT.Args[0].Symbol
		if sym != nil {
			if ft, found := c.fieldTypeOf(sym, v.Name); found {
				c.recordGenericMemberFact(v, sym)
				return ft
			}
		}
		// The generic arg may have resolved to an unrelated same-named
		// editor/mirror symbol while the written name is an import
		// alias for a graph (player<Bag>.Bag_BottomList).
		if g, ok := c.ix.graphOfAlias(c.fid(), objT.Args[0].Name); ok && (sym == nil || g.ID != sym.ID) {
			if ft, found := c.fieldTypeOf(g, v.Name); found {
				c.recordGenericMemberFact(v, g)
				return ft
			}
		}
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
				// here we only need its type. Literal inits classify
				// directly without re-checking (avoids duplicate
				// diagnostics and init-reference recursion).
				if lit, ok := f.Init.(*ast.LiteralExpr); ok {
					return literalType(lit), true
				}
				return TypeInfo{Class: ClassUnknown}, true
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

// recordEnumMemberFact decodes the resolved enum member literal
// (explicit value or auto-increment) and records it for lowering.
func (c *checker) recordEnumMemberFact(v ast.Node, sym *Symbol, member string) {
	if c.memberFacts == nil {
		return
	}
	fact := MemberFact{Kind: MemberFactEnum, EnumType: sym.ID.Name}
	elem := ""
	if sym.ElementType != nil {
		elem = sym.ElementType.Type.Name
	}
	fact.EnumBoxed = elem == "int64"
	if !fact.EnumBoxed && c.ix.mirror != nil {
		if id, ok := c.ix.mirror.TypesByName[sym.ID.Name]; ok && id != 0 {
			for _, nm := range []string{"Type", "EventID", "Property"} {
				if bid, ok2 := c.ix.mirror.TypesByName[nm]; ok2 && bid == id {
					fact.EnumBoxed = true
				}
			}
		}
	}
	next := int64(0)
	for _, m := range sym.EnumMembers {
		text := ""
		isStr := false
		if lit, ok := m.Value.(*ast.LiteralExpr); ok && lit != nil {
			text = lit.Text
			isStr = lit.Kind == ast.LitString
			if lit.Kind == ast.LitInt {
				digits := strings.ReplaceAll(strings.TrimPrefix(text, "-"), "_", "")
				if n, err := strconv.ParseInt(digits, 10, 64); err == nil {
					if lit.Neg || strings.HasPrefix(text, "-") {
						n = -n
					}
					next = n + 1
				}
			}
		} else {
			text = strconv.FormatInt(next, 10)
			next++
		}
		if m.Name == member {
			fact.EnumText = text
			fact.EnumString = isStr || elem == "string"
			break
		}
	}
	if fact.EnumText != "" {
		c.memberFacts[v] = fact
	}
}

func (c *checker) graphMemberSymbol(graph *Symbol, name string) (*Symbol, bool) {
	for _, s := range c.ix.byOwnerName[ownerKey{module: graph.ID.Module, owner: graph.ID.Name, name: name}] {
		if s.ID.Kind == KindField || s.ID.Kind == KindFunc {
			return s, true
		}
	}
	return nil, false
}

// resolvePropID resolves a component property wire ID from the
// editor snapshot and builtin mirror tables (unique across files).
func (ix *Index) resolvePropID(comp, member string) (uint64, bool) {
	names := []string{comp}
	if i := strings.LastIndex(comp, "."); i >= 0 && i+1 < len(comp) {
		names = append(names, comp[i+1:])
	}
	found := map[uint64]bool{}
	if ix.editor != nil {
		for _, n := range names {
			if id, ok := ix.editor.PropID(n, member); ok {
				found[id] = true
			}
		}
	}
	if ix.mirror != nil {
		for _, file := range sortedKeys(ix.mirror.ComponentsByFile) {
			for _, n := range names {
				c, ok := ix.mirror.ComponentsByFile[file][n]
				if !ok {
					continue
				}
				for _, p := range c.Props {
					if p.Name == member && p.ID != 0 {
						found[uint64(p.ID)] = true
					}
				}
			}
		}
	}
	if len(found) != 1 {
		return 0, false
	}
	for id := range found {
		return id, true
	}
	return 0, false
}

// propertyFact builds a baked property fact for (component, member).
// kind selects receiver-read (MemberFactProperty) vs static-value
// (MemberFactPropertyValue) encoding.
func (c *checker) propertyFact(comp, member string, kind MemberFactKind) MemberFact {
	f := MemberFact{Kind: kind, Component: comp}
	if id, ok := c.ix.resolvePropID(comp, member); ok {
		f.ID, f.HasID = id, true
	}
	return f
}

// recordGenericMemberFact records the static resolution of a
// recv<GraphOrComp>.Member access for lowering.
func (c *checker) recordGenericMemberFact(v *ast.MemberExpr, sym *Symbol) {
	if c.memberFacts == nil {
		return
	}
	switch sym.ID.Kind {
	case KindGraph:
		if fsym, ok := c.graphMemberSymbol(sym, v.Name); ok && fsym.ID.Kind == KindField {
			c.memberFacts[v] = MemberFact{
				Kind:        MemberFactGraphField,
				Graph:       sym.ID.Name,
				GraphModule: sym.ID.Module,
				FieldSpan:   fsym.Span,
			}
		}
	case KindComponent:
		c.memberFacts[v] = c.propertyFact(sym.ID.Name, v.Name, MemberFactProperty)
	case KindTuple:
		if slot, ok := c.tupleSlot(sym, v.Name); ok {
			c.memberFacts[v] = MemberFact{Kind: MemberFactTuple, Slot: slot}
		}
	}
}

// tupleSlot returns the declaration slot index of a tuple field.
func (c *checker) tupleSlot(sym *Symbol, name string) (int, bool) {
	for i, f := range c.ix.mergedFields(sym) {
		if f.Name == name {
			return i, true
		}
	}
	return 0, false
}

// recordAliasGraphFieldFact records a graph-field fact when the alias
// imports a module declaring a static graph with this field.
func (c *checker) recordAliasGraphFieldFact(v *ast.MemberExpr, imp *ImportRef) {
	if c.memberFacts == nil || imp == nil {
		return
	}
	for _, s := range c.ix.symbols {
		if s.ID.Kind != KindGraph || s.ID.Module != imp.Module {
			continue
		}
		if fsym, ok := c.graphMemberSymbol(s, v.Name); ok && fsym.ID.Kind == KindField {
			c.memberFacts[v] = MemberFact{
				Kind:        MemberFactGraphField,
				Graph:       s.ID.Name,
				GraphModule: s.ID.Module,
				FieldSpan:   fsym.Span,
			}
			return
		}
	}
}

func (c *checker) graphMemberType(graph *Symbol, name string) (TypeInfo, bool) {
	for _, s := range c.ix.byOwnerName[ownerKey{module: graph.ID.Module, owner: graph.ID.Name, name: name}] {
		if s.ID.Kind == KindField {
			if s.Domain != nil {
				return c.classifyInFile(s.FileID, *s.Domain), true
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
	if sym != nil {
		return TypeInfo{Class: ClassNamed, Name: v.Name, Symbol: sym}
	}
	return TypeInfo{Class: ClassNamed, Name: v.Name}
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
	savedResult, savedLoop := c.funcResult, c.inLoop
	c.funcResult = fn.Sig.Result
	c.inLoop = 0
	c.checkBlock(fn.Body)
	c.funcResult, c.inLoop = savedResult, savedLoop
	c.popScope()
	if fn.Sig.Result != nil && !blockHasValueReturn(fn.Body) {
		c.diag(contract.RuleSemaReturnMismatch, fn.Span_, "anonymous function may finish without returning")
	}
}

// --- calls ---

func (c *checker) checkCallExpr(call *ast.CallExpr) TypeInfo {
	return c.checkCallNode(call, call.Callee, call.Args, call.Span_)
}

func (c *checker) checkCallStmt(stmt *ast.CallStmt) TypeInfo {
	return c.checkCallNode(stmt, stmt.Callee, stmt.Args, stmt.Span_)
}

func (c *checker) checkCallNode(node ast.Node, callee ast.Expr, args []ast.Expr, span contract.Span) TypeInfo {
	sig, calleeSym, unchecked := c.callSignature(callee, span)
	if c.calls != nil {
		fact := CallFact{Sig: sig, Unchecked: unchecked}
		if calleeSym != nil {
			fact.Target = calleeSym.ID
			fact.HasTarget = true
		}
		c.calls[node] = fact
	}
	if unchecked || sig == nil {
		// Still check argument expressions; out args define locals.
		for _, a := range args {
			if out, ok := a.(*ast.OutVarArgExpr); ok {
				c.define(out.Name, TypeInfo{Class: ClassUnknown})
				if c.exprTypes != nil {
					c.exprTypes[a] = TypeInfo{Class: ClassUnknown}
				}
			} else {
				c.checkExpr(a)
			}
		}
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
		want := c.classify(prm.Type)
		if out, ok := a.(*ast.OutVarArgExpr); ok {
			if !prm.Out {
				c.diag(contract.RuleSemaOutArg, a.Span(), "out var argument for non-out parameter %s", prm.Name)
			}
			c.define(out.Name, want)
			if c.exprTypes != nil {
				c.exprTypes[a] = want
			}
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
		return c.classify(*sig.Result)
	}
	return voidInfo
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
			if t.Class == ClassFunc && t.Func != nil {
				return &t.Func.Sig, nil, false
			}
			return nil, nil, true
		}
		if c.fields != nil {
			if _, ok := c.fields[cal.Name]; ok {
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
			return sig, sym, false
		}
		if sig, sym, ok := c.methodSignature(cal); ok {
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
	if arg.Qualifier != "" {
		if res := c.ix.ResolveType(c.fid(), arg.Qualifier, arg.Type.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindGraph {
			gsym = res.Symbol
		}
	} else if res := c.ix.ResolveType(c.fid(), "", arg.Type.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindGraph {
		gsym = res.Symbol
	} else if g, ok := c.ix.graphOfAlias(c.fid(), arg.Type.Name); ok {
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
