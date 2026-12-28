package sema

import (
	"fmt"
	"path/filepath"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/toolchain"
)

// ElementEnumFact is one element-enum value usage recorded at member resolve.
type ElementEnumFact struct {
	EnumID   uint64
	Value    any // int64 or string
	FileID   contract.FileID
	Span     contract.Span
}

// CheckResult is the typed handoff from sema to later phases.
// It keeps Check() backward-compatible while exposing semantic facts
// needed by P6 lowering (no stringly re-resolution).
type CheckResult struct {
	Index       *Index
	Diagnostics []contract.Diagnostic
	ExprTypes   map[ast.Expr]TypeInfo
	// Refs is the closed-union resolution of every value-position
	// Ident/Member/Call/EntityRef node (see ref.go).
	Refs map[ast.Node]Ref
	// RefMissing lists value nodes that reached no Ref (coverage gate;
	// must be empty on stock-valid corpus outside known exceptions).
	RefMissing []string
	// ElementEnumValues records element-enum member values keyed by enum type ID.
	ElementEnumValues map[uint64][]any
}

// Check builds the registry and type-checks project files.
// It returns the index plus all diagnostics (registry + checking)
// in deterministic order: build order, then per-file check order.
func Check(gen *toolchain.Generation, project []source.File) (*Index, []contract.Diagnostic) {
	r := CheckWithResult(gen, project)
	return r.Index, r.Diagnostics
}

// CheckWithResult is the additive typed-handoff entry point.
func CheckWithResult(gen *toolchain.Generation, project []source.File) *CheckResult {
	ix, diags := Build(gen, project)
	c := &checker{
		ix:        ix,
		exprTypes: map[ast.Expr]TypeInfo{},
		refs:      map[ast.Node]Ref{},
	}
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
		c.asyncCtx = false
		if info.Parsed.Kind == ast.GraphFileKind && info.Parsed.Graph != nil {
			c.checkGraph(info.Parsed.Graph)
		} else {
			c.checkHeader(info.Parsed)
		}
	}
	diags = append(diags, c.diags...)
	return &CheckResult{Index: ix, Diagnostics: diags, ExprTypes: c.exprTypes, Refs: c.refs, RefMissing: c.refMissing, ElementEnumValues: c.elementEnumValues}
}

type checker struct {
	ix                *Index
	diags             []contract.Diagnostic
	file              *FileInfo
	graph             *ast.GraphDecl
	fields            map[string]TypeInfo
	scopes            []map[string]TypeInfo
	funcResult        *ast.DomainType
	inLoop            int
	asyncCtx          bool
	exprTypes         map[ast.Expr]TypeInfo
	refs              map[ast.Node]Ref
	refMissing        []string
	refMissingSeen    map[ast.Node]bool
	elementEnumValues map[uint64][]any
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
	// Pre-register every field type so initializers may reference
	// later-declared fields (stock allows forward references).
	for _, elem := range g.Body {
		fd, ok := elem.(*ast.FieldDecl)
		if !ok {
			continue
		}
		if fd.Type != nil {
			t := c.classify(*fd.Type)
			if t.Class == ClassUnknown {
				c.diag(contract.RuleSemaUnresolvedName, fd.Type.Span_, "unknown type %s", fd.Type.Type.Name)
			}
			c.fields[fd.Name] = t
		} else {
			c.fields[fd.Name] = TypeInfo{Class: ClassUnknown}
		}
	}
	for _, elem := range g.Body {
		fd, ok := elem.(*ast.FieldDecl)
		if !ok {
			continue
		}
		t := c.fields[fd.Name]
		if fd.Type == nil && fd.Init != nil {
			// Inferred types are computed in the second pass below.
			t = TypeInfo{Class: ClassUnknown}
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
			c.checkEventListenerPlatform(member)
			c.pushScope()
			for _, p := range member.Params {
				c.define(p.Name, c.classify(p.Type))
			}
			saved := c.funcResult
			savedAsync := c.asyncCtx
			c.funcResult = nil
			// Event rules bind with async=true in V1
			// (graphfile.go:402): wait/async calls are legal inside.
			c.asyncCtx = true
			c.checkBlock(member.Body)
			c.funcResult = saved
			c.asyncCtx = savedAsync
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
	savedResult, savedLoop, savedAsync := c.funcResult, c.inLoop, c.asyncCtx
	c.funcResult = sig.Result
	c.inLoop = 0
	c.asyncCtx = async
	c.checkBlock(body)
	c.funcResult, c.inLoop, c.asyncCtx = savedResult, savedLoop, savedAsync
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
			c.diag(contract.RuleSemaControlFlow, stmt.Span_, "break outside loop")
		}
	case *ast.ContinueStmt:
		if c.inLoop == 0 {
			c.diag(contract.RuleSemaControlFlow, stmt.Span_, "continue outside loop")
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
			c.diag(contract.RuleSemaBadOperand, stmt.Span_, "++/-- requires a numeric target")
		}
	case *ast.CallStmt:
		c.checkCallStmt(stmt)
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
				// List range key is the int index (V1 iterator).
				keyT, _ = builtinScalarInfo(dialect.BuiltinInt)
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
		// Iterator type is always int (V1 IndexControl, D-4).
		intInfo, _ := builtinScalarInfo(dialect.BuiltinInt)
		c.define(cl.Var, intInfo)
		c.checkLoopDomain(c.checkExpr(cl.End), cl.End.Span())
		if cl.Step != nil {
			c.checkLoopDomain(c.checkExpr(cl.Step), cl.Step.Span())
		} else if _, ok1 := literalIntExpr(cl.Start); !ok1 {
			c.diag(contract.RuleSemaControlFlow, cl.Start.Span(), "for loop without step requires literal bounds")
		} else if _, ok2 := literalIntExpr(cl.End); !ok2 {
			c.diag(contract.RuleSemaControlFlow, cl.End.Span(), "for loop without step requires literal bounds")
		}
	}
	c.inLoop++
	c.checkBlock(stmt.Body)
	c.inLoop--
}

// literalIntExpr reports whether e is an integer literal (possibly
// parenthesized or negated), mirroring V1 literalOnly for for-steps.
func literalIntExpr(e ast.Expr) (int64, bool) {
	switch v := e.(type) {
	case *ast.LiteralExpr:
		if v.Kind != ast.LitInt {
			return 0, false
		}
		return 0, true
	case *ast.ParenExpr:
		return literalIntExpr(v.Value)
	case *ast.UnaryExpr:
		if v.Op == ast.OpNeg {
			return literalIntExpr(v.Value)
		}
	}
	return 0, false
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
	// V1 setter-mode compound accepts int64 targets (arithmetic
	// setter on int64), like indexed updates.
	allowInt64 := isIndex || DomainOf(targetT) == DomainInt64
	c.checkBinaryOperands(binOp, stmt.Value.Span(), targetT, valueT, allowInt64)
}

func isVectorType(t TypeInfo) bool {
	if t.Class != ClassNamed {
		return false
	}
	// Typed identity only: classify and the literal constructors tag
	// Builtin at creation, so no spelling/symbol-name fallback here.
	switch t.Builtin {
	case dialect.BuiltinVector2, dialect.BuiltinVector3, dialect.BuiltinQuaternion:
		return true
	}
	return false
}

// vectorAxisOf resolves a written member name to a typed axis for a
// vector-typed value. Axis validity is per-carrier data in dialect
// (V1 VectorExpressions: Vector2 X/Y, Vector3 X/Y/Z, Quaternion
// none); ParseVectorAxis is the single spelling boundary.
func vectorAxisOf(t TypeInfo, member string) (dialect.VectorAxis, bool) {
	if !isVectorType(t) {
		return dialect.VectorAxisNone, false
	}
	ax, ok := dialect.ParseVectorAxis(member)
	if !ok {
		return dialect.VectorAxisNone, false
	}
	if !t.Builtin.HasVectorAxis(ax) {
		return dialect.VectorAxisNone, false
	}
	return ax, true
}

// builtinTypeRef builds a type ref for a dialect builtin by its
// canonical name (SSoT = dialect.BuiltinType table).
func builtinTypeRef(bt dialect.BuiltinType) ast.DomainType {
	return ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: bt.Name()}}
}

func typeName(t TypeInfo) string { return t.Display() }

func (c *checker) graphPlatform() string {
	if c.graph == nil {
		return ""
	}
	for _, d := range c.graph.Decorators {
		if d.Kind == ast.DecoratorCustom && d.Name == "platform_client" {
			return "client"
		}
		if d.Kind == ast.DecoratorCustom && d.Name == "platform_server" {
			return "server"
		}
	}
	return "server"
}

func declPlatform(decs []ast.Decorator) string {
	for _, d := range decs {
		if d.Kind == ast.DecoratorCustom && d.Name == "platform_client" {
			return "client"
		}
		if d.Kind == ast.DecoratorCustom && d.Name == "platform_server" {
			return "server"
		}
	}
	return ""
}

func (c *checker) symbolPlatform(sym *Symbol) string {
	if sym == nil || sym.Span.File == contract.NoFileID {
		return ""
	}
	info, ok := c.ix.byID[sym.Span.File]
	if !ok || info == nil || info.Parsed == nil {
		return ""
	}
	for _, d := range info.Parsed.HeaderDecls {
		switch dd := d.(type) {
		case *ast.EventHeaderDecl:
			if sym.ID.Kind == KindEvent && dd.Name == sym.ID.Name {
				return declPlatform(dd.Decorators)
			}
		case *ast.FuncHeaderDecl:
			if sym.ID.Kind == KindFunc && dd.Name == sym.ID.Name {
				return declPlatform(dd.Decorators)
			}
		case *ast.FuncDecl:
			if sym.ID.Kind == KindFunc && dd.Name == sym.ID.Name {
				return declPlatform(dd.Decorators)
			}
		case *ast.ComponentDecl:
			if sym.ID.Kind == KindComponent && dd.Name.Type.Name == sym.ID.Name {
				return declPlatform(dd.Decorators)
			}
		case *ast.EnumDecl:
			if sym.ID.Kind == KindEnum && dd.Name.Type.Name == sym.ID.Name {
				return declPlatform(dd.Decorators)
			}
		case *ast.TupleDecl:
			if sym.ID.Kind == KindTuple && dd.Name.Type.Name == sym.ID.Name {
				return declPlatform(dd.Decorators)
			}
		}
	}
	return ""
}

func (c *checker) checkSymbolPlatform(sym *Symbol, name string, span contract.Span) {
	if sym == nil || c.graph == nil {
		return
	}
	gp := c.graphPlatform()
	if gp == "" {
		return
	}
	ep := c.symbolPlatform(sym)
	if ep == "" || ep == gp {
		return
	}
	kind := "CallNonServerMetaWithServer"
	if gp == "client" {
		kind = "CallNonClientMetaWithClient"
	}
	if name == "" {
		name = sym.ID.Name
	}
	c.diag(contract.RuleSemaTypeMismatch, span, "%s", "Error_"+kind+":"+name)
}

func (c *checker) checkEventListenerPlatform(ev *ast.EventListenerDecl) {
	if ev == nil || c.graph == nil {
		return
	}
	gp := c.graphPlatform()
	name := ""
	if len(ev.Segments) > 0 {
		name = ev.Segments[len(ev.Segments)-1]
	}
	if name == "" {
		return
	}
	// Resolve local/module event declaration platform.
	var candidates []*Symbol
	if len(ev.Segments) == 2 {
		alias := ev.Segments[0]
		var imp *ImportRef
		for i := range c.file.Imports {
			if c.file.Imports[i].Alias == alias {
				imp = &c.file.Imports[i]
				break
			}
		}
		if imp != nil {
			for _, s := range c.ix.byModuleName[modNameKey{module: imp.Module, name: name}] {
				if s.ID.Kind == KindEvent {
					candidates = append(candidates, s)
				}
			}
			if len(candidates) == 0 {
				for _, s := range c.ix.byName[name] {
					if s.ID.Kind != KindEvent {
						continue
					}
					if s.ID.Module == imp.Module || strings.TrimSuffix(filepath.Base(s.ID.Module), filepath.Ext(s.ID.Module)) == strings.TrimSuffix(filepath.Base(imp.Module), filepath.Ext(imp.Module)) {
						candidates = append(candidates, s)
					}
				}
			}
		}
	} else {
		for _, s := range c.ix.byName[name] {
			if s.ID.Kind == KindEvent {
				candidates = append(candidates, s)
			}
		}
	}
	if len(candidates) > 0 {
		c.recordEventRef(ev, candidates[0])
	}
	if gp == "" {
		return
	}
	for _, s := range candidates {
		ep := c.symbolPlatform(s)
		if ep == "" || ep == gp {
			continue
		}
		kind := "CallNonServerMetaWithServer"
		if gp == "client" {
			kind = "CallNonClientMetaWithClient"
		}
		c.diag(contract.RuleSemaTypeMismatch, ev.Span_, "%s", "Error_"+kind+":"+name)
		return
	}
}

// --- expressions ---
