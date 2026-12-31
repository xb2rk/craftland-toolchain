package sema

import (
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
)

func (c *checker) checkExpr(e ast.Expr) TypeInfo {
	t := c.checkExprInner(e)
	if c.exprTypes != nil && e != nil {
		c.exprTypes[e] = t
	}
	c.finishRef(e)
	return t
}

// finishRef completes the Ref union for one checked value node: any
// tracked node kind still without a Ref is counted as missing
// (coverage gate). Writers record Refs directly at resolution sites.
func (c *checker) finishRef(e ast.Expr) {
	if e == nil {
		return
	}
	switch e.(type) {
	case *ast.IdentExpr:
		if _, ok := c.refs[e]; !ok {
			c.noteRefMissing(e)
		}
	case *ast.MemberExpr:
		if _, ok := c.refs[e]; !ok {
			c.noteRefMissing(e)
		}
	case *ast.CallExpr:
		if _, ok := c.refs[e]; !ok {
			c.noteRefMissing(e)
		}
	case *ast.EntityRefExpr:
		if _, ok := c.refs[e]; !ok {
			c.noteRefMissing(e)
		}
	}
}

func (c *checker) checkExprInner(e ast.Expr) TypeInfo {
	switch v := e.(type) {
	case nil:
		return TypeInfo{Class: ClassUnknown}
	case *ast.LiteralExpr:
		return literalType(v)
	case *ast.IdentExpr:
		return c.checkIdent(v)
	case *ast.EntityRefExpr:
		// thisEntity/globalEntity are two independent entity
		// singletons (receiver entity vs session-global entity).
		// They are NOT `entity<Entity>` / `entity<Global>` and NOT
		// "entity with Entity/Global component". The bare type is
		// the builtin entity type; component view is expressed only
		// via explicit generic postfix `thisEntity<T>`.
		// DEBT: validate exact static type against real corpus/oracle
		// (e.g. PVZFCC server `thisEntity<Player> == Owner`,
		// client `thisEntity == GetLocalPlayer()`).
		c.recordRef(v, Ref{Kind: RefEntityRef, Global: v.Global})
		return c.classify(ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "entity"}})
	case *ast.ParenExpr:
		return c.checkExpr(v.Value)
	case *ast.UnaryExpr:
		return c.checkUnary(v)
	case *ast.BinaryExpr:
		return c.checkBinary(v)
	case *ast.CastExpr:
		return c.checkCast(v)
	case *ast.TypeofExpr:
		// typeof(arg) yields a Type value. Unknown type args are not
		// diagnosed here yet (P5.0.6: stock-probe whether unknown
		// meta/type names are accepted or rejected). Real-corpus
		// typeof args observed so far resolve as normal
		// types/components.
		info, _ := builtinScalarInfo(dialect.BuiltinTypeType)
		return info
	case *ast.MemberExpr:
		return c.checkMember(v)
	case *ast.IndexExpr:
		objT := c.checkExpr(v.Object)
		c.checkExpr(v.Index)
		if objT.Class == ClassGeneric && len(objT.Args) > 0 {
			if objT.Family == ast.FamilyList {
				return objT.Args[0]
			}
			if objT.Family == ast.FamilyMap && len(objT.Args) > 1 {
				return objT.Args[1]
			}
		}
		return TypeInfo{Class: ClassUnknown}
	case *ast.GenericPostfixExpr:
		objT := c.checkExpr(v.Object)
		// Generic arguments that do not resolve to a known type are
		// accepted silently for now (P5.0.6 probe pending). Real
		// corpus includes script-alias generic postfix forms (e.g.
		// entity<SomeScriptAlias> used as module-qualified call
		// receiver); do not treat script aliases as meta-types.
		// thisEntity<T> / globalEntity<T>: retarget the entity arg.
		if _, isRef := v.Object.(*ast.EntityRefExpr); isRef && len(v.Args) == 1 {
			return c.ix.Classify(c.fid(), ast.DomainType{Type: ast.TypeRef{
				Kind: ast.TypeGeneric, Name: "entity", Family: ast.FamilyEntity, Args: v.Args,
			}})
		}
		// entityVar<T>: retarget an existing entity<W> to entity<T>.
		if objT.Class == ClassGeneric && objT.Family == ast.FamilyEntity && len(v.Args) == 1 {
			return c.ix.Classify(c.fid(), ast.DomainType{Type: ast.TypeRef{
				Kind: ast.TypeGeneric, Name: "entity", Family: ast.FamilyEntity, Args: v.Args,
			}})
		}
		if objT.Class != ClassUnknown {
			return objT
		}
		if len(v.Args) == 1 {
			// Unknown receiver: the postfix still denotes an
			// entity view of the argument component (V1 Typ
			// construction for expr<Arg> operands).
			return c.ix.Classify(c.fid(), ast.DomainType{Type: ast.TypeRef{
				Kind: ast.TypeGeneric, Name: "entity", Family: ast.FamilyEntity, Args: v.Args,
			}})
		}
		return TypeInfo{Class: ClassUnknown}
	case *ast.CallExpr:
		return c.checkCallExpr(v)
	case *ast.OutVarArgExpr:
		c.diag(contract.RuleSemaOutArg, v.Span_, "out var argument outside a call")
		return TypeInfo{Class: ClassUnknown}
	case *ast.AnonFuncExpr:
		c.checkAnonFunc(v)
		return TypeInfo{Class: ClassFunc}
	case *ast.VectorLitExpr:
		for _, el := range v.Elems {
			c.checkExpr(el)
		}
		// Grammar boundary: the written head spelling resolves to its
		// typed builtin identity once, here at construction. Going
		// through classify attaches the registry symbol, so SameType
		// compares identity instead of falling back to spelling. In
		// hermetic generations without a mirror the registry cannot
		// resolve the head; keep the dialect-tagged construction.
		if t := c.classify(ast.DomainType{Type: ast.TypeRef{Name: v.Head}}); t.Symbol != nil {
			return t
		}
		bt, _ := dialect.BuiltinByName(v.Head)
		return TypeInfo{Class: ClassNamed, Name: v.Head, Builtin: bt}
	case *ast.ListLitExpr:
		return c.checkListLit(v)
	case *ast.MapLitExpr:
		return c.checkMapLit(v)
	case *ast.TupleLitExpr:
		return c.checkTupleLit(v)
	case *ast.LocStringLitExpr:
		textT := c.checkExpr(v.Text)
		if textT.Class != ClassUnknown && !isStringScalar(textT) {
			c.diag(contract.RuleSemaTypeMismatch, v.Text.Span(), "LocString text must be string")
		}
		if v.Args != nil && v.Args.Type == nil {
			// Bare args bind against List<object> (V1
			// bindExpectedOperand(findChild(loc, KindListV), "List<object>")).
			objT := c.classify(ast.DomainType{Type: ast.TypeRef{Name: "object"}})
			for _, el := range v.Args.Elems {
				c.checkExprExpected(el, objT)
			}
		} else if v.Args != nil {
			c.checkExpr(v.Args)
		}
		// V1 Typ for locStr composites is "LocString" itself
		// (binding.go:140), resolved here through the registry.
		return c.classify(ast.DomainType{Type: ast.TypeRef{Name: "LocString"}})
	case *ast.IdentLiteralExpr:
		c.checkTypeKnown(v.Type, v.Type.Span_)
		if res := c.ix.ResolveType(c.fid(), v.Type.Qualifier, v.Type.Type.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindEnum {
			c.recordEnumRef(v, res.Symbol, v.Name)
		}
		return c.classify(v.Type)
	}
	return TypeInfo{Class: ClassUnknown}
}

// checkExprExpected checks e with a hint type, mirroring V1
// bindTypedValue/bindCollectionLiteral: bare composites take their
// type from expected (empty braces in a Map context are a Map;
// object context implies List<object>), and int/float literals
// promote to BigFloat under a BigFloat expectation.
func (c *checker) checkExprExpected(e ast.Expr, expected TypeInfo) TypeInfo {
	t := c.checkExprExpectedInner(e, expected)
	if c.exprTypes != nil && e != nil {
		c.exprTypes[e] = t
	}
	return t
}

func (c *checker) checkExprExpectedInner(e ast.Expr, expected TypeInfo) TypeInfo {
	if expected.Class == ClassUnknown {
		return c.checkExpr(e)
	}
	switch v := e.(type) {
	case *ast.ParenExpr:
		return c.checkExprExpected(v.Value, expected)
	case *ast.TupleLitExpr:
		return c.checkTupleLitExpected(v, expected)
	case *ast.CallExpr:
		// List.New/Map.New are collection constructors: with a
		// collection expectation of the same family their result
		// takes the expected type (V1 collectionConstructorFits).
		if fam, isCtor := collectionConstructorFamily(v); isCtor &&
			expected.Class == ClassGeneric && expected.Family == fam {
			c.checkCallExpr(v)
			return expected
		}
		return c.checkExpr(e)
	case *ast.LiteralExpr:
		if expected.Builtin == dialect.BuiltinBigFloat && (v.Kind == ast.LitInt || v.Kind == ast.LitFloat) {
			return expected
		}
		got := c.checkExpr(e)
		// Literal-only reverse nominal (V1 bindLiteralCast): a literal
		// of the underlying type retypes to a define type whose
		// nominal parents contain it (e.g. "x" into Token:string).
		// Variables do not get this clause (D-10, strictIn).
		for _, parent := range c.ix.nominalParents(expected) {
			if SameType(parent, got) {
				return expected
			}
		}
		return got
	case *ast.ListLitExpr:
		if v.Type == nil && expected.Class == ClassGeneric {
			if expected.Family == ast.FamilyMap && len(v.Elems) == 0 {
				return expected
			}
			if expected.Family == ast.FamilyList && len(expected.Args) > 0 {
				elemExp := expected.Args[0]
				for _, el := range v.Elems {
					et := c.checkExprExpected(el, elemExp)
					if !c.ix.strictIn(et, elemExp, true) {
						c.diag(contract.RuleSemaTypeMismatch, el.Span(), "list element type mismatch")
					}
				}
				return expected
			}
		}
		return c.checkListLit(v)
	case *ast.MapLitExpr:
		if v.Type == nil && expected.Class == ClassGeneric && expected.Family == ast.FamilyMap && len(expected.Args) > 1 {
			keyExp, valExp := expected.Args[0], expected.Args[1]
			for _, item := range v.Items {
				kt := c.checkExprExpected(item.Key, keyExp)
				vt := c.checkExprExpected(item.Value, valExp)
				if !c.ix.strictIn(kt, keyExp, true) || !c.ix.strictIn(vt, valExp, true) {
					c.diag(contract.RuleSemaTypeMismatch, item.Span_, "map entry type mismatch")
				}
			}
			return expected
		}
		return c.checkMapLit(v)
	}
	return c.checkExpr(e)
}

// collectionConstructorFamily reports whether call is the
// List.New / Map.New factory constructor (List.fcc:113
// `func New(length int, capacity int) List<object>`, Map.fcc:11
// `func New() Map<object, object>`) — distinct from brace
// literals List<T>{...}/Map<K,V>{...}, whose elements are written
// out. V1 collectionConstructorFits lets the untyped factory
// result fit any expected collection of the same family.
func collectionConstructorFamily(call *ast.CallExpr) (ast.GenericFamily, bool) {
	member, ok := call.Callee.(*ast.MemberExpr)
	if !ok || member.Name != "New" {
		return ast.FamilyNone, false
	}
	id, ok := member.Object.(*ast.IdentExpr)
	if !ok {
		return ast.FamilyNone, false
	}
	switch bt, _ := dialect.BuiltinByName(id.Name); bt {
	case dialect.BuiltinList:
		return ast.FamilyList, true
	case dialect.BuiltinMap:
		return ast.FamilyMap, true
	}
	return ast.FamilyNone, false
}

func literalType(v *ast.LiteralExpr) TypeInfo {
	switch v.Kind {
	case ast.LitInt, ast.LitRune:
		info, _ := builtinScalarInfo(dialect.BuiltinInt)
		return info
	case ast.LitFloat, ast.LitImag:
		info, _ := builtinScalarInfo(dialect.BuiltinFloat)
		return info
	case ast.LitString:
		info, _ := builtinScalarInfo(dialect.BuiltinString)
		return info
	case ast.LitBool:
		info, _ := builtinScalarInfo(dialect.BuiltinBool)
		return info
	case ast.LitNil:
		return TypeInfo{Class: ClassScalar, Name: "nil", Scalar: dialect.ScalarNil}
	case ast.LitColor:
		info, _ := builtinScalarInfo(dialect.BuiltinColor)
		return info
	}
	return TypeInfo{Class: ClassUnknown}
}

func (c *checker) checkIdent(v *ast.IdentExpr) TypeInfo {
	if t, ok := c.lookupLocal(v.Name); ok {
		c.recordRef(v, Ref{Kind: RefLocalSlot})
		return t
	}
	if c.fields != nil {
		if t, ok := c.fields[v.Name]; ok {
			c.recordRef(v, Ref{Kind: RefSelfField, Span: selfFieldSpan(c.graph, v.Name)})
			return t
		}
	}

	// Event names used as values resolve to EventID operands
	// (V1 bindEvent in bindExpectedType).
	callRes := c.ix.ResolveCallable(c.fid(), "", v.Name)
	if callRes.Found && callRes.Symbol.ID.Kind == KindEvent {
		c.recordEventRef(v, callRes.Symbol)
		return c.classify(builtinTypeRef(dialect.BuiltinEventID))
	}
	// Bare graph references through an import alias resolve to
	// ScriptID operands (V1 bindGraphRef via graphImport).
	if imp, ok := c.ix.importByAlias(c.fid(), v.Name); ok && imp.Tier == TierProject {
		if fi, ok2 := c.ix.byPath[imp.Module]; ok2 && fi.Parsed != nil && fi.Parsed.Graph != nil {
			c.recordRef(v, Ref{Kind: RefGraphRef, Module: imp.Module, Graph: fi.Parsed.Graph.Name})
			return c.classify(builtinTypeRef(dialect.BuiltinScriptID))
		}
	}
	// Function names used as values (V1 bindFunctionValue):
	// own-graph and visible header funcs carry a func type.
	if callRes.Found && callRes.Symbol.ID.Kind == KindFunc && callRes.Symbol.Sig != nil {
		c.recordRef(v, Ref{Kind: RefFuncValue, Module: callRes.Symbol.ID.Module, FuncName: callRes.Symbol.ID.Name, Span: NameSpanOf(callRes.Symbol)})
		return TypeInfo{Class: ClassFunc, Name: v.Name, Symbol: callRes.Symbol,
			Func: &ast.FuncTypeRef{Async: callRes.Symbol.Async, Sig: *callRes.Symbol.Sig}}
	}
	// Type names used as values (enum-type heads etc.) resolve
	// without a diagnostic; bare unknowns do not.
	if res := c.ix.ResolveType(c.fid(), "", v.Name); res.Found {
		if res.Symbol != nil && res.Symbol.ID.Kind != KindGraph {
			c.recordRef(v, Ref{Kind: RefTypeName, Module: res.Symbol.ID.Module, Graph: res.Symbol.ID.Name})
		}
		if res.Symbol != nil && res.Symbol.ID.Kind == KindGraph {
			c.recordRef(v, Ref{Kind: RefGraphRef, Module: res.Symbol.ID.Module, Graph: res.Symbol.ID.Name})
		}
		// Reconstruct as classify of that name in this file.
		return c.classify(ast.DomainType{Type: ast.TypeRef{Name: v.Name}})
	}
	c.diag(contract.RuleSemaUnresolvedName, v.Span_, "unresolved name %s", v.Name)
	return TypeInfo{Class: ClassUnknown}
}

func (c *checker) checkUnary(v *ast.UnaryExpr) TypeInfo {
	t := c.checkExpr(v.Value)
	switch v.Op {
	case ast.OpNot:
		// NOTE: V1 bindOperator imposes no domain restriction on `!`;
		// v2.5 restricts to bool/int and no stock probe yet overturns
		// it, so the stricter rule stands until the accept/reject
		// matrix pins it (inventory D-3 remainder).
		if d := DomainOf(t); d != DomainNotNumeric && d != DomainBool && d != DomainInt {
			c.diag(contract.RuleSemaBadOperand, v.Span_, "! requires a bool or int operand")
		}
		info, _ := builtinScalarInfo(dialect.BuiltinBool)
		return info
	case ast.OpNeg, ast.OpPos:
		// V1 numberType excludes int64 for unary +/- (D-3).
		if t.Class != ClassUnknown {
			switch DomainOf(t) {
			case DomainInt, DomainFloat, DomainNumber, DomainBigFloat:
			default:
				c.diag(contract.RuleSemaBadOperand, v.Span_, "unary +/- requires an int, float, Number or BigFloat operand")
			}
		}
		return t
	case ast.OpBitNot:
		if t.Class != ClassUnknown && !isIntScalar(t) && DomainOf(t) != DomainInt64 {
			c.diag(contract.RuleSemaBadOperand, v.Span_, "~ requires an int operand")
		}
		info, _ := builtinScalarInfo(dialect.BuiltinInt)
		return info
	}
	return t
}

func (c *checker) checkBinary(v *ast.BinaryExpr) TypeInfo {
	return c.checkBinaryMode(v.Op, v.Span_, v.Left, v.Right, false)
}

// checkBinaryOperands mirrors V1 bindBinaryOperatorMode: string
// concat for `+` with a string operand, exact-int bitwise,
// arithmetic over int/float/Number/BigFloat (int64 only when
// allowInt64, i.e. indexed compound updates), equality accepts
// any pair, logical requires exact bool, ordering requires
// canOrder operands. Result type precedence mirrors V1:
// BigFloat > float > Number > int64 (compound) > left operand.
func (c *checker) checkBinaryOperands(op ast.BinaryOp, span contract.Span, lt, rt TypeInfo, allowInt64 bool) TypeInfo {
	// String concat wins over unknown propagation: a literal/variable
	// string operand types the whole chain even when the other side
	// is untyped (e.g. range iterators over table rows).
	if op == ast.OpAdd && (isStringScalar(lt) || isStringScalar(rt)) {
		info, _ := builtinScalarInfo(dialect.BuiltinString)
		return info
	}
	if lt.Class == ClassUnknown || rt.Class == ClassUnknown {
		return TypeInfo{Class: ClassUnknown}
	}
	// Vector matrix (V1 bindVectorOperator at checker level):
	// scalar*vector allowed; vector op vector requires same type
	// (and no vector*vector); scalar op vector otherwise rejected.
	// Comparisons/logical/bitwise never enter the vector path
	// (V1 bindOperator tries vectors only for arithmetic tokens).
	if (isVectorType(lt) || isVectorType(rt)) && isArithmeticOp(op) {
		if op == ast.OpMul && numberScalarType(lt) && isVectorType(rt) {
			return rt
		}
		if isVectorType(lt) {
			if op == ast.OpMul && numberScalarType(rt) {
				return lt
			}
			if op != ast.OpMul && SameType(lt, rt) {
				return lt
			}
		}
		c.diag(contract.RuleSemaBadOperand, span, "unsupported vector operation")
		return TypeInfo{Class: ClassUnknown}
	}
	ld, rd := DomainOf(lt), DomainOf(rt)
	switch op {
	case ast.OpOr, ast.OpAnd:
		if !isBoolScalar(lt) || !isBoolScalar(rt) {
			c.diag(contract.RuleSemaBadOperand, span, "logical operator requires bool operands")
		}
		info, _ := builtinScalarInfo(dialect.BuiltinBool)
		return info
	case ast.OpEq, ast.OpNeq:
		info, _ := builtinScalarInfo(dialect.BuiltinBool)
		return info
	case ast.OpLt, ast.OpLte, ast.OpGt, ast.OpGte:
		if !canOrder(lt) || !canOrder(rt) {
			c.diag(contract.RuleSemaBadOperand, span, "ordering comparison requires numeric operands")
			return TypeInfo{Class: ClassUnknown}
		}
		info, _ := builtinScalarInfo(dialect.BuiltinBool)
		return info
	case ast.OpBitAnd, ast.OpBitOr, ast.OpBitXor, ast.OpShl, ast.OpShr:
		if !isIntScalar(lt) || !isIntScalar(rt) {
			c.diag(contract.RuleSemaBadOperand, span, "bitwise/shift operator requires int operands")
			return TypeInfo{Class: ClassUnknown}
		}
		info, _ := builtinScalarInfo(dialect.BuiltinInt)
		return info
	default: // arithmetic
		numeric := func(d NumericDomain) bool {
			return arithmeticDomain(d) || allowInt64 && d == DomainInt64
		}
		if !numeric(ld) || !numeric(rd) || op == ast.OpMod && (ld == DomainBigFloat || rd == DomainBigFloat) {
			c.diag(contract.RuleSemaBadOperand, span, "arithmetic operator requires numeric operands")
			return TypeInfo{Class: ClassUnknown}
		}
		if ld == DomainBigFloat || rd == DomainBigFloat {
			if lt.Builtin == dialect.BuiltinBigFloat {
				return lt
			}
			return rt
		}
		if ld == DomainFloat || rd == DomainFloat {
			info, _ := builtinScalarInfo(dialect.BuiltinFloat)
			return info
		}
		if ld == DomainNumber || rd == DomainNumber {
			if lt.Builtin == dialect.BuiltinNumber {
				return lt
			}
			if rt.Builtin == dialect.BuiltinNumber {
				return rt
			}
			return lt
		}
		if allowInt64 && (ld == DomainInt64 || rd == DomainInt64) {
			info, _ := builtinScalarInfo(dialect.BuiltinInt64)
			return info
		}
		return lt
	}
}
