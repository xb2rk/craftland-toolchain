package sema

import (
	"fmt"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/dialect"
	"craftland/compiler-v2.5/internal/frontend/ast"
	"craftland/compiler-v2.5/internal/source"
	"craftland/compiler-v2.5/internal/toolchain"
)

// Check builds the registry and type-checks project files.
// It returns the index plus all diagnostics (registry + checking)
// in deterministic order: build order, then per-file check order.
func Check(gen *toolchain.Generation, project []source.File) (*Index, []contract.Diagnostic) {
	ix, diags := Build(gen, project)
	c := &checker{ix: ix}
	for _, info := range ix.files {
		if info.Tier != TierProject || info.Parsed == nil {
			continue
		}
		c.file = info
		c.scopes = nil
		c.graph = nil
		c.fields = nil
		c.funcResult = nil
		c.inLoop = 0
		if info.Parsed.Kind == ast.GraphFileKind && info.Parsed.Graph != nil {
			c.checkGraph(info.Parsed.Graph)
		} else {
			c.checkHeader(info.Parsed)
		}
	}
	diags = append(diags, c.diags...)
	return ix, diags
}

type checker struct {
	ix         *Index
	diags      []contract.Diagnostic
	file       *FileInfo
	graph      *ast.GraphDecl
	fields     map[string]TypeInfo
	scopes     []map[string]TypeInfo
	funcResult *ast.DomainType
	inLoop     int
}

var voidInfo = TypeInfo{Class: ClassVoid}

func (c *checker) diag(rule contract.RuleID, span contract.Span, format string, args ...interface{}) {
	c.diags = append(c.diags, contract.Diagnostic{
		Rule: rule, Severity: contract.SeverityError, Phase: contract.PhaseSema,
		Span: span, Message: fmt.Sprintf(format, args...),
	})
}

func (c *checker) fid() contract.FileID { return c.file.ID }

func (c *checker) classify(dt ast.DomainType) TypeInfo {
	return c.ix.Classify(c.fid(), dt)
}

func (c *checker) pushScope() {
	c.scopes = append(c.scopes, map[string]TypeInfo{})
}

func (c *checker) popScope() {
	c.scopes = c.scopes[:len(c.scopes)-1]
}

func (c *checker) define(name string, t TypeInfo) {
	if name == "" || len(c.scopes) == 0 {
		return
	}
	c.scopes[len(c.scopes)-1][name] = t
}

func (c *checker) lookupLocal(name string) (TypeInfo, bool) {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if t, ok := c.scopes[i][name]; ok {
			return t, true
		}
	}
	return TypeInfo{}, false
}

// --- file-level checking ---

func (c *checker) checkGraph(g *ast.GraphDecl) {
	c.graph = g
	c.fields = map[string]TypeInfo{}
	// Fields first so functions can reference them regardless of order.
	for _, elem := range g.Body {
		fd, ok := elem.(*ast.FieldDecl)
		if !ok {
			continue
		}
		var t TypeInfo
		if fd.Type != nil {
			t = c.classify(*fd.Type)
			if t.Class == ClassUnknown {
				c.diag(contract.RuleSemaUnresolvedName, fd.Type.Span_, "unknown type %s", fd.Type.Type.Name)
			}
		}
		if fd.Init != nil {
			var initT TypeInfo
			if fd.Type != nil {
				initT = c.checkExprExpected(fd.Init, t)
			} else {
				initT = c.checkExpr(fd.Init)
			}
			if fd.Type != nil {
				if !c.ix.StrictAssignable(initT, t) {
					c.diag(contract.RuleSemaTypeMismatch, fd.Init.Span(), "field %s initializer type mismatch", fd.Name)
				}
			} else {
				t = initT
			}
		}
		c.fields[fd.Name] = t
	}
	for _, elem := range g.Body {
		switch member := elem.(type) {
		case *ast.FuncDecl:
			c.checkFunc(member.Sig, member.Body, member.Async, member.Span_)
		case *ast.EventListenerDecl:
			c.pushScope()
			for _, p := range member.Params {
				c.define(p.Name, c.classify(p.Type))
			}
			saved := c.funcResult
			c.funcResult = nil
			c.checkBlock(member.Body)
			c.funcResult = saved
			c.popScope()
		}
	}
}

func (c *checker) checkHeader(f *ast.File) {
	for _, d := range f.HeaderDecls {
		switch decl := d.(type) {
		case *ast.FuncHeaderDecl:
			c.checkSigTypes(decl.Sig, decl.Span_)
			if decl.Async && decl.Sig.Result != nil {
				c.diag(contract.RuleSemaReturnMismatch, decl.Span_, "async func %s must not declare a result", decl.Name)
			}
		case *ast.EventHeaderDecl:
			for _, p := range decl.Params {
				c.checkTypeKnown(p.Type, p.Span_)
			}
		case *ast.DefineTypeDecl:
			if decl.Domain != nil {
				c.checkTypeKnown(*decl.Domain, decl.Domain.Span_)
			}
		case *ast.AliasDecl:
			c.checkAliasKnown(decl.Type)
		}
	}
}

func (c *checker) checkSigTypes(sig ast.Signature, span contract.Span) {
	for _, p := range sig.Params {
		c.checkTypeKnown(p.Type, p.Span_)
	}
	if sig.Result != nil {
		c.checkTypeKnown(*sig.Result, sig.Result.Span_)
	}
}

func (c *checker) checkTypeKnown(dt ast.DomainType, span contract.Span) {
	if c.classify(dt).Class == ClassUnknown {
		c.diag(contract.RuleSemaUnresolvedName, span, "unknown type %s", dt.Type.Name)
	}
}

func (c *checker) checkAliasKnown(e ast.AliasExpr) {
	switch v := e.(type) {
	case *ast.AliasTypeExpr:
		c.checkTypeKnown(v.Type, v.Type.Span_)
	case *ast.AliasParenExpr:
		c.checkAliasKnown(v.Inner)
	case *ast.AliasBinaryExpr:
		c.checkAliasKnown(v.Left)
		c.checkAliasKnown(v.Right)
	}
}

func (c *checker) checkFunc(sig ast.Signature, body *ast.BlockStmt, async bool, span contract.Span) {
	if async && sig.Result != nil {
		c.diag(contract.RuleSemaReturnMismatch, span, "async func must not declare a result")
	}
	c.checkSigTypes(sig, span)
	c.pushScope()
	for _, p := range sig.Params {
		c.define(p.Name, c.classify(p.Type))
	}
	savedResult, savedLoop := c.funcResult, c.inLoop
	c.funcResult = sig.Result
	c.inLoop = 0
	c.checkBlock(body)
	c.funcResult, c.inLoop = savedResult, savedLoop
	c.popScope()
	// Stock accepts value functions whose branches return without a
	// final fallthrough return (fish-it corpus: long if/else-if
	// chains with no else). The proven tightening (D-029) targets
	// functions with no value-return at all.
	if sig.Result != nil && !blockHasValueReturn(body) {
		c.diag(contract.RuleSemaReturnMismatch, span, "function declared to return %s has no return value", sig.Result.Type.Name)
	}
}

func blockHasValueReturn(b *ast.BlockStmt) bool {
	if b == nil {
		return false
	}
	for _, s := range b.Stmts {
		if stmtHasValueReturn(s) {
			return true
		}
	}
	return false
}

func stmtHasValueReturn(s ast.Stmt) bool {
	switch v := s.(type) {
	case *ast.ReturnStmt:
		return v.Value != nil
	case *ast.BlockStmt:
		return blockHasValueReturn(v)
	case *ast.IfStmt:
		if blockHasValueReturn(v.Then) {
			return true
		}
		return v.Else != nil && stmtHasValueReturn(v.Else)
	case *ast.WhileStmt:
		return blockHasValueReturn(v.Body)
	case *ast.ForStmt:
		return blockHasValueReturn(v.Body)
	case *ast.SwitchStmt:
		for _, cl := range v.Clauses {
			for _, inner := range cl.Body {
				if stmtHasValueReturn(inner) {
					return true
				}
			}
		}
	}
	return false
}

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

// --- statements ---

func (c *checker) checkStmt(s ast.Stmt) {
	switch stmt := s.(type) {
	case *ast.BlockStmt:
		c.checkBlock(stmt)
	case *ast.ReturnStmt:
		c.checkReturn(stmt)
	case *ast.BreakStmt:
		if c.inLoop == 0 {
			c.diag(contract.RuleSemaTypeMismatch, stmt.Span_, "break outside loop")
		}
	case *ast.ContinueStmt:
		if c.inLoop == 0 {
			c.diag(contract.RuleSemaTypeMismatch, stmt.Span_, "continue outside loop")
		}
	case *ast.VarDeclStmt:
		c.checkVarDecl(stmt.Decl)
	case *ast.AssignStmt:
		targetT := c.checkExpr(stmt.Target)
		valueT := c.checkExprExpected(stmt.Value, targetT)
		if stmt.Op == ast.AssignOpEq {
			if !c.ix.StrictAssignable(valueT, targetT) {
				c.diag(contract.RuleSemaTypeMismatch, stmt.Value.Span(), "cannot assign %s to %s", typeName(valueT), typeName(targetT))
			}
		} else {
			c.checkCompound(stmt, targetT, valueT)
		}
	case *ast.FuncPointAssignStmt:
		c.checkExpr(stmt.Target)
		c.checkAnonFunc(stmt.Value)
	case *ast.SelfModifyStmt:
		t := c.checkExpr(stmt.Target)
		if d := DomainOf(t); d != DomainNotNumeric && !isNumericDomain(d) {
			c.diag(contract.RuleSemaTypeMismatch, stmt.Span_, "++/-- requires a numeric target")
		}
	case *ast.CallStmt:
		c.checkCall(stmt.Callee, stmt.Args, stmt.Span_)
	case *ast.ExprStmt:
		c.checkExpr(stmt.Expr)
	case *ast.IfStmt:
		c.checkCond(stmt.Cond)
		c.checkBlock(stmt.Then)
		if stmt.Else != nil {
			c.checkStmt(stmt.Else)
		}
	case *ast.WhileStmt:
		c.checkCond(stmt.Cond)
		c.inLoop++
		c.checkBlock(stmt.Body)
		c.inLoop--
	case *ast.ForStmt:
		c.checkFor(stmt)
	case *ast.SwitchStmt:
		c.checkExpr(stmt.Subject)
		for _, cl := range stmt.Clauses {
			if cl.Value != nil {
				c.checkExpr(cl.Value)
			}
			for _, s2 := range cl.Body {
				c.checkStmt(s2)
			}
		}
	}
}

func (c *checker) checkFor(stmt *ast.ForStmt) {
	c.pushScope()
	defer c.popScope()
	if stmt.Range != nil {
		rangeT := c.checkExpr(stmt.Range.Expr)
		keyT := TypeInfo{Class: ClassUnknown}
		valT := TypeInfo{Class: ClassUnknown}
		if rangeT.Class == ClassGeneric && len(rangeT.Args) > 0 {
			if rangeT.Family == ast.FamilyList {
				valT = rangeT.Args[0]
			} else if rangeT.Family == ast.FamilyMap && len(rangeT.Args) > 1 {
				keyT, valT = rangeT.Args[0], rangeT.Args[1]
			}
		}
		c.define(stmt.Range.Key, keyT)
		c.define(stmt.Range.Value, valT)
	}
	if stmt.Clause != nil {
		cl := stmt.Clause
		startT := c.checkExpr(cl.Start)
		c.checkLoopDomain(startT, cl.Start.Span())
		c.define(cl.Var, startT)
		c.checkLoopDomain(c.checkExpr(cl.End), cl.End.Span())
		if cl.Step != nil {
			c.checkLoopDomain(c.checkExpr(cl.Step), cl.Step.Span())
		}
	}
	c.inLoop++
	c.checkBlock(stmt.Body)
	c.inLoop--
}

func (c *checker) checkLoopDomain(t TypeInfo, span contract.Span) {
	d := DomainOf(t)
	if d == DomainInt || d == DomainFloat || d == DomainNumber || t.Class == ClassUnknown {
		return
	}
	c.diag(contract.RuleSemaTypeMismatch, span, "for loop bounds must be int or float")
}

func (c *checker) checkCond(e ast.Expr) {
	if e == nil {
		return
	}
	t := c.checkExpr(e)
	switch DomainOf(t) {
	case DomainBool, DomainInt, DomainFloat:
		return
	case DomainNotNumeric:
		if t.Class == ClassUnknown {
			return
		}
		c.diag(contract.RuleSemaTypeMismatch, e.Span(), "condition must be bool or numeric")
	}
}

func (c *checker) checkReturn(stmt *ast.ReturnStmt) {
	if stmt.Value == nil {
		if c.funcResult != nil {
			c.diag(contract.RuleSemaReturnMismatch, stmt.Span_, "return without a value in value-returning function")
		}
		return
	}
	if c.funcResult == nil {
		c.checkExpr(stmt.Value)
		c.diag(contract.RuleSemaReturnMismatch, stmt.Span_, "returning a value from a void function")
		return
	}
	expected := c.classify(*c.funcResult)
	t := c.checkExprExpected(stmt.Value, expected)
	if !c.ix.PermissiveAssignable(t, expected) {
		c.diag(contract.RuleSemaReturnMismatch, stmt.Value.Span(), "cannot return %s as %s", typeName(t), typeName(expected))
	}
}

func (c *checker) checkVarDecl(decl *ast.VarDecl) {
	var declared TypeInfo
	hasDeclared := false
	if decl.Type != nil {
		declared = c.classify(*decl.Type)
		hasDeclared = true
		if declared.Class == ClassUnknown {
			c.diag(contract.RuleSemaUnresolvedName, decl.Type.Span_, "unknown type %s", decl.Type.Type.Name)
		}
	}
	var initT TypeInfo
	hasInit := false
	if decl.Init != nil {
		if anon, ok := decl.Init.(*ast.AnonFuncExpr); ok {
			c.checkAnonFunc(anon)
			initT = TypeInfo{Class: ClassFunc}
		} else if hasDeclared {
			initT = c.checkExprExpected(decl.Init, declared)
		} else {
			initT = c.checkExpr(decl.Init)
		}
		hasInit = true
	}
	if hasDeclared && hasInit && !c.ix.StrictAssignable(initT, declared) {
		c.diag(contract.RuleSemaTypeMismatch, decl.Init.Span(), "cannot initialize %s with %s", typeName(declared), typeName(initT))
	}
	vart := declared
	if !hasDeclared {
		vart = initT
	}
	c.define(decl.Name, vart)
}

func (c *checker) checkCompound(stmt *ast.AssignStmt, targetT, valueT TypeInfo) {
	if isStringScalar(targetT) {
		return // string concat accepts any RHS (V1 bindBinaryOperatorMode + case, D-029)
	}
	// Map compound op to its binary op; indexed targets use the
	// V1 compound mode that also accepts int64 arithmetic.
	var binOp ast.BinaryOp
	switch stmt.Op {
	case ast.AssignOpAdd:
		binOp = ast.OpAdd
	case ast.AssignOpSub:
		binOp = ast.OpSub
	case ast.AssignOpMul:
		binOp = ast.OpMul
	case ast.AssignOpDiv:
		binOp = ast.OpDiv
	case ast.AssignOpMod:
		binOp = ast.OpMod
	case ast.AssignOpBitAnd:
		binOp = ast.OpBitAnd
	case ast.AssignOpBitOr:
		binOp = ast.OpBitOr
	case ast.AssignOpBitXor:
		binOp = ast.OpBitXor
	case ast.AssignOpShl:
		binOp = ast.OpShl
	case ast.AssignOpShr:
		binOp = ast.OpShr
	default:
		return
	}
	_, isIndex := stmt.Target.(*ast.IndexExpr)
	c.checkBinaryOperands(binOp, stmt.Value.Span(), targetT, valueT, isIndex)
}

func isVectorType(t TypeInfo) bool {
	if t.Class != ClassNamed {
		return false
	}
	switch t.Name {
	case "Vector2", "Vector3", "Quaternion":
		return true
	}
	return t.Symbol != nil && (t.Symbol.ID.Name == "Vector2" || t.Symbol.ID.Name == "Vector3" || t.Symbol.ID.Name == "Quaternion")
}

// Base component argument spellings for host/global entity views
// (V1 Typ entity<Entity> / entity<Global>, binding.go:163-168).
const (
	baseEntityArg   = "Entity"
	globalEntityArg = "Global"
)

// entityGenericDT builds `entity<Arg>` as a domain type for
// thisEntity/globalEntity typing.
func entityGenericDT(arg string) ast.DomainType {
	return ast.DomainType{Type: ast.TypeRef{
		Kind: ast.TypeGeneric, Name: "entity", Family: ast.FamilyEntity,
		Args: []ast.DomainType{{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: arg}}},
	}}
}

func typeName(t TypeInfo) string { return t.Display() }

// --- expressions ---

func (c *checker) checkExpr(e ast.Expr) TypeInfo {
	switch v := e.(type) {
	case nil:
		return TypeInfo{Class: ClassUnknown}
	case *ast.LiteralExpr:
		return literalType(v)
	case *ast.IdentExpr:
		return c.checkIdent(v)
	case *ast.EntityRefExpr:
		arg := baseEntityArg
		if v.Global {
			arg = globalEntityArg
		}
		return c.ix.Classify(c.fid(), entityGenericDT(arg))
	case *ast.ParenExpr:
		return c.checkExpr(v.Value)
	case *ast.UnaryExpr:
		return c.checkUnary(v)
	case *ast.BinaryExpr:
		return c.checkBinary(v)
	case *ast.CastExpr:
		return c.checkCast(v)
	case *ast.TypeofExpr:
		// Unknown typeof arguments are not diagnosed here: editor
		// meta-types (e.g. ZombieRegistry) are not yet in the
		// registry tiers; typeof still yields a Type value.
		return TypeInfo{Class: ClassScalar, Name: "Type"}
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
		// Generic arguments referencing unmodeled editor meta-types
		// are accepted silently (same limitation as typeof above).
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
		return c.checkCall(v.Callee, v.Args, v.Span_)
	case *ast.OutVarArgExpr:
		c.diag(contract.RuleSemaTypeMismatch, v.Span_, "out var argument outside a call")
		return TypeInfo{Class: ClassUnknown}
	case *ast.AnonFuncExpr:
		c.checkAnonFunc(v)
		return TypeInfo{Class: ClassFunc}
	case *ast.VectorLitExpr:
		for _, el := range v.Elems {
			c.checkExpr(el)
		}
		return TypeInfo{Class: ClassNamed, Name: v.Head}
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
	if expected.Class == ClassUnknown {
		return c.checkExpr(e)
	}
	switch v := e.(type) {
	case *ast.ParenExpr:
		return c.checkExprExpected(v.Value, expected)
	case *ast.CallExpr:
		// List.New/Map.New are collection constructors: with a
		// collection expectation of the same family their result
		// takes the expected type (V1 collectionConstructorFits).
		if fam, isCtor := collectionConstructorFamily(v); isCtor &&
			expected.Class == ClassGeneric && expected.Family == fam {
			c.checkCall(v.Callee, v.Args, v.Span_)
			return expected
		}
		return c.checkExpr(e)
	case *ast.LiteralExpr:
		if expected.Name == "BigFloat" && (v.Kind == ast.LitInt || v.Kind == ast.LitFloat) {
			return expected
		}
		return c.checkExpr(e)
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
	switch id.Name {
	case "List":
		return ast.FamilyList, true
	case "Map":
		return ast.FamilyMap, true
	}
	return ast.FamilyNone, false
}

func literalType(v *ast.LiteralExpr) TypeInfo {
	switch v.Kind {
	case ast.LitInt, ast.LitRune:
		return TypeInfo{Class: ClassScalar, Name: "int", Scalar: dialect.ScalarInt}
	case ast.LitFloat, ast.LitImag:
		return TypeInfo{Class: ClassScalar, Name: "float", Scalar: dialect.ScalarFloat}
	case ast.LitString:
		return TypeInfo{Class: ClassScalar, Name: "string", Scalar: dialect.ScalarString}
	case ast.LitBool:
		return TypeInfo{Class: ClassScalar, Name: "bool", Scalar: dialect.ScalarBool}
	case ast.LitNil:
		return TypeInfo{Class: ClassScalar, Name: "nil", Scalar: dialect.ScalarNil}
	case ast.LitColor:
		return TypeInfo{Class: ClassScalar, Name: "Color", ColorCarrier: true}
	}
	return TypeInfo{Class: ClassUnknown}
}

func (c *checker) checkIdent(v *ast.IdentExpr) TypeInfo {
	if t, ok := c.lookupLocal(v.Name); ok {
		return t
	}
	if c.fields != nil {
		if t, ok := c.fields[v.Name]; ok {
			return t
		}
	}

	// Event names used as values resolve to EventID operands
	// (V1 bindEvent in bindExpectedType).
	if res := c.ix.ResolveCallable(c.fid(), "", v.Name); res.Found && res.Symbol.ID.Kind == KindEvent {
		return c.classify(ast.DomainType{Type: ast.TypeRef{Name: "EventID"}})
	}
	// Bare graph references through an import alias resolve to
	// ScriptID operands (V1 bindGraphRef via graphImport).
	if imp, ok := c.ix.importByAlias(c.fid(), v.Name); ok && imp.Tier == TierProject {
		if fi, ok2 := c.ix.byPath[imp.Module]; ok2 && fi.Parsed != nil && fi.Parsed.Graph != nil {
			return c.classify(ast.DomainType{Type: ast.TypeRef{Name: "ScriptID"}})
		}
	}
	// Function names used as values (V1 bindFunctionValue):
	// own-graph and visible header funcs carry a func type.
	if res := c.ix.ResolveCallable(c.fid(), "", v.Name); res.Found && res.Symbol.ID.Kind == KindFunc && res.Symbol.Sig != nil {
		return TypeInfo{Class: ClassFunc, Name: v.Name, Symbol: res.Symbol,
			Func: &ast.FuncTypeRef{Async: res.Symbol.Async, Sig: *res.Symbol.Sig}}
	}
	// Type names used as values (enum-type heads etc.) resolve
	// without a diagnostic; bare unknowns do not.
	if res := c.ix.ResolveType(c.fid(), "", v.Name); res.Found {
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
		if d := DomainOf(t); d != DomainNotNumeric && d != DomainBool && d != DomainInt {
			c.diag(contract.RuleSemaTypeMismatch, v.Span_, "! requires a bool or int operand")
		}
		return TypeInfo{Class: ClassScalar, Name: "bool", Scalar: dialect.ScalarBool}
	case ast.OpNeg, ast.OpPos:
		if d := DomainOf(t); d == DomainNotNumeric && t.Class != ClassUnknown {
			c.diag(contract.RuleSemaTypeMismatch, v.Span_, "unary +/- requires a numeric operand")
		}
		return t
	case ast.OpBitNot:
		if d := DomainOf(t); d == DomainNotNumeric && t.Class != ClassUnknown {
			c.diag(contract.RuleSemaTypeMismatch, v.Span_, "~ requires an int operand")
		}
		return TypeInfo{Class: ClassScalar, Name: "int", Scalar: dialect.ScalarInt}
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
	if lt.Class == ClassUnknown || rt.Class == ClassUnknown {
		return TypeInfo{Class: ClassUnknown}
	}
	if op == ast.OpAdd && (isStringScalar(lt) || isStringScalar(rt)) {
		return TypeInfo{Class: ClassScalar, Name: "string", Scalar: dialect.ScalarString}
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
		c.diag(contract.RuleSemaTypeMismatch, span, "unsupported vector operation")
		return TypeInfo{Class: ClassUnknown}
	}
	ld, rd := DomainOf(lt), DomainOf(rt)
	switch op {
	case ast.OpOr, ast.OpAnd:
		if !isBoolScalar(lt) || !isBoolScalar(rt) {
			c.diag(contract.RuleSemaTypeMismatch, span, "logical operator requires bool operands")
		}
		return TypeInfo{Class: ClassScalar, Name: "bool", Scalar: dialect.ScalarBool}
	case ast.OpEq, ast.OpNeq:
		return TypeInfo{Class: ClassScalar, Name: "bool", Scalar: dialect.ScalarBool}
	case ast.OpLt, ast.OpLte, ast.OpGt, ast.OpGte:
		if !canOrder(lt) || !canOrder(rt) {
			c.diag(contract.RuleSemaTypeMismatch, span, "ordering comparison requires numeric operands")
			return TypeInfo{Class: ClassUnknown}
		}
		return TypeInfo{Class: ClassScalar, Name: "bool", Scalar: dialect.ScalarBool}
	case ast.OpBitAnd, ast.OpBitOr, ast.OpBitXor, ast.OpShl, ast.OpShr:
		if !isIntScalar(lt) || !isIntScalar(rt) {
			c.diag(contract.RuleSemaTypeMismatch, span, "bitwise/shift operator requires int operands")
			return TypeInfo{Class: ClassUnknown}
		}
		return TypeInfo{Class: ClassScalar, Name: "int", Scalar: dialect.ScalarInt}
	default: // arithmetic
		numeric := func(d NumericDomain) bool {
			return arithmeticDomain(d) || allowInt64 && d == DomainInt64
		}
		if !numeric(ld) || !numeric(rd) || op == ast.OpMod && (ld == DomainBigFloat || rd == DomainBigFloat) {
			c.diag(contract.RuleSemaTypeMismatch, span, "arithmetic operator requires numeric operands")
			return TypeInfo{Class: ClassUnknown}
		}
		if ld == DomainBigFloat || rd == DomainBigFloat {
			if lt.Name == "BigFloat" {
				return lt
			}
			return rt
		}
		if ld == DomainFloat || rd == DomainFloat {
			return TypeInfo{Class: ClassScalar, Name: "float", Scalar: dialect.ScalarFloat}
		}
		if ld == DomainNumber || rd == DomainNumber {
			if lt.Name == "Number" {
				return lt
			}
			if rt.Name == "Number" {
				return rt
			}
			return lt
		}
		if allowInt64 && (ld == DomainInt64 || rd == DomainInt64) {
			return TypeInfo{Class: ClassScalar, Name: "int64", Scalar: dialect.ScalarInt}
		}
		return lt
	}
}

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
	return t.Class == ClassScalar && t.Name == "string"
}

func isBoolScalar(t TypeInfo) bool {
	return t.Class == ClassScalar && t.Name == "bool"
}

func isIntScalar(t TypeInfo) bool {
	return t.Class == ClassScalar && t.Name == "int"
}

// numberScalarType mirrors V1 numberType spellings for vector
// scalar operands: int, float, Number.
func numberScalarType(t TypeInfo) bool {
	if t.Class == ClassScalar {
		return t.Name == "int" || t.Name == "float"
	}
	return t.Name == "Number"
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
		if src.Class == ClassScalar && src.Name != "object" {
			c.diag(contract.RuleSemaTypeMismatch, v.Span_, "cannot cast %s to tuple type", typeName(src))
		}
	}
	return target
}

func (c *checker) checkMember(v *ast.MemberExpr) TypeInfo {
	// Module-qualified type access: Game.E (then .A chains onto it).
	if id, ok := v.Object.(*ast.IdentExpr); ok {
		if _, isAlias := c.ix.importByAlias(c.fid(), id.Name); isAlias {
			if res := c.ix.ResolveType(c.fid(), id.Name, v.Name); res.Found {
				return c.classify(ast.DomainType{Qualifier: id.Name, Type: ast.TypeRef{Name: v.Name}})
			}
			return TypeInfo{Class: ClassUnknown}
		}
	}
	// Enum member: Object is a type name resolving to an enum.
	if id, ok := v.Object.(*ast.IdentExpr); ok {
		if res := c.ix.ResolveType(c.fid(), "", id.Name); res.Found && res.Symbol.ID.Kind == KindEnum {
			for _, m := range res.Symbol.EnumMembers {
				if m.Name == v.Name {
					return c.classify(ast.DomainType{Type: ast.TypeRef{Name: id.Name}})
				}
			}
			c.diag(contract.RuleSemaUnresolvedName, v.Span_, "enum %s has no member %s", id.Name, v.Name)
			return TypeInfo{Class: ClassUnknown}
		}
		if t, ok := c.lookupLocal(id.Name); ok && t.Symbol != nil {
			if ft, found := c.fieldTypeOf(t.Symbol, v.Name); found {
				return ft
			}
		}
		if c.fields != nil {
			if t, ok := c.fields[id.Name]; ok && t.Symbol != nil {
				if ft, found := c.fieldTypeOf(t.Symbol, v.Name); found {
					return ft
				}
			}
		}
		// Graph-typed owner: OtherGraph.Field / OtherGraph.Func()
		if res := c.ix.ResolveType(c.fid(), "", id.Name); res.Found && res.Symbol.ID.Kind == KindGraph {
			if ft, found := c.graphMemberType(res.Symbol, v.Name); found {
				return ft
			}
		}
		// Static property access on a component/tuple type name
		// (Transform.Position, SkyBox.LightColor) yields a Property
		// handle, not the field value type (V1 bindPropertyValue
		// static path; V2 expr.go:137-142).
		if res := c.ix.ResolveType(c.fid(), "", id.Name); res.Found &&
			res.Symbol.ID.Kind == KindComponent {
			if _, found := c.fieldTypeOf(res.Symbol, v.Name); found {
				return c.classify(ast.DomainType{Type: ast.TypeRef{Name: "Property"}})
			}
		}
	}
	objT := c.checkExpr(v.Object)
	if objT.Symbol != nil {
		if ft, found := c.fieldTypeOf(objT.Symbol, v.Name); found {
			return ft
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
	}
	for _, f := range v.Fields {
		var vt TypeInfo
		checkedWithExpect := false
		if sym != nil {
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
			if !found {
				c.diag(contract.RuleSemaUnresolvedName, f.Span_, "type %s has no field %s", v.Name, f.Name)
			}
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

func (c *checker) checkCall(callee ast.Expr, args []ast.Expr, span contract.Span) TypeInfo {
	sig, calleeSym, unchecked := c.callSignature(callee, span)
	if unchecked || sig == nil {
		// Still check argument expressions; out args define locals.
		for _, a := range args {
			if out, ok := a.(*ast.OutVarArgExpr); ok {
				c.define(out.Name, TypeInfo{Class: ClassUnknown})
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
				c.diag(contract.RuleSemaTypeMismatch, a.Span(), "out var argument for non-out parameter %s", prm.Name)
			}
			c.define(out.Name, want)
			continue
		}
		if prm.Out {
			c.diag(contract.RuleSemaTypeMismatch, a.Span(), "parameter %s requires an out var argument", prm.Name)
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
	if want.Args[0].Name != "object" && want.Args[0].Scalar != dialect.ScalarObject {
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
