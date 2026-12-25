package sema

import (
	"fmt"
	"strings"

	"craftland/compiler-v2/internal/alloc"
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
)

// SymKind classifies a symbol.
// The kind matters for diagnostics and for later stages (e.g. a call target vs a
// value name).
type SymKind uint8

const (
	SymInvalid SymKind = iota
	SymImport
	SymGraph
	SymField
	SymFunc
	SymParam
	SymVar
	SymType
)

func (k SymKind) String() string {
	switch k {
	case SymImport:
		return "import"
	case SymGraph:
		return "graph"
	case SymField:
		return "field"
	case SymFunc:
		return "func"
	case SymParam:
		return "param"
	case SymVar:
		return "var"
	case SymType:
		return "type"
	default:
		return "symbol(?)"
	}
}

// Symbol is a resolved name binding.
type Symbol struct {
	ID   ir.SymbolID
	Kind SymKind
	Name string
	Type ir.TypeID
	Span diag.Pos
}

// TypeKind classifies a resolved type.
type TypeKind uint8

const (
	TypeInvalid TypeKind = iota
	TypeBuiltin
	TypeGraph
	TypeAlias
	TypeComponent
	TypeEnum
)

// Type is a resolved type entry.
type Type struct {
	ID         ir.TypeID
	Kind       TypeKind
	Name       string
	Underlying ir.TypeID // for aliases
}

// Result is the semantic analysis output.
// The AST nodes are annotated in place (Symbol/Type IDs). The symbol/type tables
// are returned so later stages (lowering/emit) can read resolved meaning without
// re-walking scopes.
type Result struct {
	File    *ir.File
	Symbols []Symbol
	Types   []Type
}

// Resolver performs name/type resolution over a parsed file.
//
// Why a dedicated pass (not "just do it in parser"): syntax should stay dumb
// about meaning. Sema owns the rules that bind names and types so those rules
// are testable in isolation and fail with stable diagnostics.
// EnumValueLookup provides v1-proven element-enum member values (optional).
type EnumValueLookup interface {
	LookupEnumMember(enumName, member string) (str string, isString bool, localType uint64, ok bool)
	HasEnum(name string) bool
}

type Resolver struct {
	hasImports  bool
	moduleIndex EnumValueLookup
	alloc  *alloc.Allocator
	diags  diag.Diagnostics
	types  []Type
	syms   []Symbol
	scopes []scope

	// Builtin type IDs cached for quick assignment.
	typeInt    ir.TypeID
	typeBool   ir.TypeID
	typeString ir.TypeID
	typeVoid   ir.TypeID
	typeObject ir.TypeID
	typeFloat  ir.TypeID
}

type scope struct {
	names map[string]ir.SymbolID
}

func newScope() scope { return scope{names: map[string]ir.SymbolID{}} }

// Resolve runs semantic analysis and returns a result plus diagnostics.
// The input file is mutated in place with resolved IDs.
func Resolve(file *ir.File) (Result, diag.Diagnostics) {
	return ResolveWithExtraTypes(file, nil)
}

// ExtraType seeds a cross-file type name (e.g. alias/component declared in another file).
type ExtraType struct {
	Name       string
	Kind       TypeKind
	Underlying string // alias target type name, if known
}

// ResolveWithExtraTypes resolves with additional predeclared types.
func ResolveWithExtraTypes(file *ir.File, extras []ExtraType) (Result, diag.Diagnostics) {
	return ResolveWithExtraTypesAndIndex(file, extras, nil)
}

// ResolveWithExtraTypesAndIndex resolves with predeclared types and optional module index.
func ResolveWithExtraTypesAndIndex(file *ir.File, extras []ExtraType, ix EnumValueLookup) (Result, diag.Diagnostics) {
	r := &Resolver{alloc: alloc.New(), moduleIndex: ix}
	r.initBuiltins()
	for _, ex := range extras {
		if _, ok := r.lookupType(ex.Name); ok {
			continue
		}
		id := r.alloc.Type()
		under := ir.TypeID(0)
		if ex.Underlying != "" {
			under, _ = r.lookupType(ex.Underlying)
		}
		r.types = append(r.types, Type{ID: id, Kind: ex.Kind, Name: ex.Name, Underlying: under})
	}
	// second pass to resolve alias underlyings that referenced other extras
	for i := range r.types {
		if r.types[i].Kind == TypeAlias && r.types[i].Underlying == 0 {
			for _, ex := range extras {
				if ex.Name == r.types[i].Name && ex.Underlying != "" {
					if id, ok := r.lookupType(ex.Underlying); ok { r.types[i].Underlying = id }
				}
			}
		}
	}
	r.resolveFile(file)
	return Result{File: file, Symbols: r.syms, Types: r.types}, r.diags
}

func (r *Resolver) initBuiltins() {
	// Builtins are installed first so their IDs are stable and easy to recognize.
	r.typeInt = r.declareBuiltinType("int")
	r.typeBool = r.declareBuiltinType("bool")
	r.typeString = r.declareBuiltinType("string")
	r.typeVoid = r.declareBuiltinType("void")
	r.typeObject = r.declareBuiltinType("object")
	r.typeFloat = r.declareBuiltinType("float")
}

func (r *Resolver) declareBuiltinType(name string) ir.TypeID {
	id := r.alloc.Type()
	r.types = append(r.types, Type{ID: id, Kind: TypeBuiltin, Name: name})
	return id
}

func (r *Resolver) resolveFile(file *ir.File) {
	r.pushScope() // file scope
	defer r.popScope()

	// 1) Declare imports and top-level types first (stable order).
	r.hasImports = len(file.Imports) > 0
	for _, imp := range file.Imports {
		r.declare(imp.Alias, SymImport, 0, imp.Span)
	}

	for _, d := range file.Decls {
		switch g := d.(type) {
		case *ir.GraphDecl:
			tid := r.alloc.Type()
			r.types = append(r.types, Type{ID: tid, Kind: TypeGraph, Name: g.Name})
			sid := r.declare(g.Name, SymGraph, tid, g.Span)
			g.Symbol = sid
		case *ir.AliasDecl:
			tid := r.alloc.Type()
			r.types = append(r.types, Type{ID: tid, Kind: TypeAlias, Name: g.Name})
			sid := r.declare(g.Name, SymType, tid, g.Span)
			g.Symbol = sid
		case *ir.ComponentDecl:
			tid := r.alloc.Type()
			r.types = append(r.types, Type{ID: tid, Kind: TypeComponent, Name: g.Name})
			sid := r.declare(g.Name, SymType, tid, g.Span)
			g.Symbol = sid
		case *ir.EnumDecl:
			tid := r.alloc.Type()
			r.types = append(r.types, Type{ID: tid, Kind: TypeEnum, Name: g.Name})
			sid := r.declare(g.Name, SymType, tid, g.Span)
			g.Symbol = sid
		}
	}

	// 2) Resolve bodies.
	for _, d := range file.Decls {
		switch n := d.(type) {
		case *ir.GraphDecl:
			r.resolveGraph(n)
		case *ir.AliasDecl:
			if n.Target != nil {
				under := r.resolveTypeName(n.Target)
				for i := range r.types {
					if r.types[i].Name == n.Name && r.types[i].Kind == TypeAlias {
						r.types[i].Underlying = under
					}
				}
			}
		case *ir.ComponentDecl:
			for _, f := range n.Fields {
				if f.Type != nil {
					r.resolveTypeName(f.Type)
				}
				if f.Init != nil {
					r.resolveExpr(f.Init)
				}
			}
		}
	}
}

func (r *Resolver) resolveGraph(g *ir.GraphDecl) {
	r.pushScope() // graph scope
	defer r.popScope()

	// Declare members first (fields + funcs) so they can be referenced within the graph.
	for _, m := range g.Members {
		switch n := m.(type) {
		case *ir.FieldDecl:
			n.Symbol = r.declare(n.Name, SymField, 0, n.Span)
		case *ir.FuncDecl:
			n.Symbol = r.declare(n.Name, SymFunc, 0, n.Span)
		}
	}

	// Then resolve member signatures/bodies.
	for _, m := range g.Members {
		switch n := m.(type) {
		case *ir.FieldDecl:
			r.resolveField(n)
		case *ir.FuncDecl:
			r.resolveFunc(n)
		}
	}
}

func (r *Resolver) resolveField(f *ir.FieldDecl) {
	f.TypeID = r.resolveTypeName(f.Type)
	if f.Symbol.IsValid() {
		r.setSymbolType(f.Symbol, f.TypeID)
	}
	if f.Init != nil {
		initType := r.resolveExpr(f.Init)
		r.checkAssignable(f.TypeID, initType, f.Span, "field initializer")
	}
}

func (r *Resolver) resolveFunc(fn *ir.FuncDecl) {
	r.pushScope() // function scope
	defer r.popScope()

	// Resolve return type first so it is known while checking return statements.
	var retType ir.TypeID
	if fn.Return != nil {
		retType = r.resolveTypeName(fn.Return)
	} else {
		retType = r.typeVoid
	}
	if fn.Symbol.IsValid() {
		r.setSymbolType(fn.Symbol, retType)
	}

	for _, p := range fn.Params {
		p.TypeID = r.resolveTypeName(p.Type)
		p.Symbol = r.declare(p.Name, SymParam, p.TypeID, p.Span)
	}

	if fn.Body != nil {
		r.resolveBlock(fn.Body, retType)
	}
}

func (r *Resolver) resolveBlock(b *ir.Block, retType ir.TypeID) {
	r.pushScope()
	defer r.popScope()
	for _, s := range b.Stmts {
		r.resolveStmt(s, retType)
	}
}

func (r *Resolver) resolveStmt(s ir.Stmt, retType ir.TypeID) {
	switch n := s.(type) {
	case *ir.VarDecl:
		n.TypeID = r.resolveTypeName(n.Type)
		n.Symbol = r.declare(n.Name, SymVar, n.TypeID, n.Span)
		if n.Init != nil {
			initType := r.resolveExpr(n.Init)
			r.checkAssignable(n.TypeID, initType, n.Span, "variable initializer")
		}
	case *ir.ReturnStmt:
		if n.Value == nil {
			if retType != 0 && retType != r.typeVoid {
				r.errorf(n.Span, diag.CodeTypeError, "missing return value for function returning %s", r.typeName(retType))
			}
			return
		}
		valType := r.resolveExpr(n.Value)
		r.checkAssignable(retType, valType, n.Span, "return value")
	case *ir.AssignStmt:
		targetType := r.resolveExpr(n.Target)
		valueType := r.resolveExpr(n.Value)
		// Only simple targets are supported in M1.
		switch n.Target.(type) {
		case *ir.NameExpr, *ir.MemberExpr:
			// ok
		default:
			r.errorf(n.Target.NodeSpan(), diag.CodeUnsupported, "unsupported assignment target")
		}
		r.checkAssignable(targetType, valueType, n.Span, "assignment")
	case *ir.ExprStmt:
		r.resolveExpr(n.Expr)
	case *ir.IfStmt:
		r.resolveExpr(n.Cond)
		if n.Then != nil {
			for _, st := range n.Then.Stmts { r.resolveStmt(st, retType) }
		}
		if n.Else != nil {
			for _, st := range n.Else.Stmts { r.resolveStmt(st, retType) }
		}
	case *ir.WhileStmt:
		r.resolveExpr(n.Cond)
		if n.Body != nil {
			for _, st := range n.Body.Stmts { r.resolveStmt(st, retType) }
		}
	case *ir.BreakStmt, *ir.ContinueStmt:
		// ok
	}
}

func (r *Resolver) resolveExpr(e ir.Expr) ir.TypeID {
	switch n := e.(type) {
	case *ir.NameExpr:
		if n.Name == "nil" {
			return 0
		}
		if n.Name == "globalEntity" || n.Name == "thisEntity" {
			// Builtin entity refs (v1 provenance: OpGlobalEntity/OpThisEntity).
			return 0
		}
		sid, ok := r.lookup(n.Name)
		if !ok {
			// DEBT: full module/StdLibrary symbol binding not ported.
			// Carry unresolved names as external placeholders so imported/type symbols
			// can flow to lowering/emit; real binding comes from v1 module tables.
			if r.hasImports || (r.moduleIndex != nil && r.moduleIndex.HasEnum(n.Name)) {
				n.Symbol = 0
				n.TypeID = 0
				return 0
			}
			r.errorf(n.Span, diag.CodeNameError, "unresolved name %q", n.Name)
			return 0
		}
		n.Symbol = sid
		n.TypeID = r.symbolType(sid)
		return n.TypeID

	case *ir.IntLit:
		n.TypeID = r.typeInt
		return n.TypeID
	case *ir.FloatLit:
		n.TypeID = r.typeFloat
		return n.TypeID
	case *ir.StringLit:
		n.TypeID = r.typeString
		return n.TypeID
	case *ir.BoolLit:
		n.TypeID = r.typeBool
		return n.TypeID

	case *ir.BinaryExpr:
		left := r.resolveExpr(n.Left)
		right := r.resolveExpr(n.Right)
		switch n.Op {
		case "+", "-", "*", "/":
			if left != 0 && left != r.typeInt {
				r.errorf(n.Span, diag.CodeTypeError, "operator %q expects int, got %s", n.Op, r.typeName(left))
			}
			if right != 0 && right != r.typeInt {
				r.errorf(n.Span, diag.CodeTypeError, "operator %q expects int, got %s", n.Op, r.typeName(right))
			}
			n.TypeID = r.typeInt
			return n.TypeID
		case "==", "!=", "<", "<=", ">", ">=":
			if left != 0 && right != 0 && left != right {
				// allow unknown/any (0) to avoid false positives in subset mode
				_ = left
			}
			n.TypeID = r.typeBool
			return n.TypeID
		case "&&", "||":
			n.TypeID = r.typeBool
			return n.TypeID
		default:
			r.errorf(n.Span, diag.CodeUnsupported, "unsupported operator %q", n.Op)
			return 0
		}

	case *ir.MemberExpr:
		// M1: resolve the object name (import/graph) and treat member as a name
		// reference that we cannot fully bind without import tables yet. We still
		// record the object resolution when possible and fail closed on unknown
		// object roots.
		objType := r.resolveExpr(n.Object)
		_ = objType
		// v1-proven dialect element-enum literal (generic table lookup).
		if ne, ok := n.Object.(*ir.NameExpr); ok && r.moduleIndex != nil {
			if str, isString, localType, ok2 := r.moduleIndex.LookupEnumMember(ne.Name, n.Name); ok2 {
				n.EnumValue = &ir.EnumLiteralValue{String: str, IsString: isString, LocalType: localType}
				if isString {
					n.TypeID = r.typeString
				}
				return n.TypeID
			}
		}
		// We can't resolve imported member symbols in M1 (no loaded module table).
		// Leave Symbol/Type unresolved rather than guessing.
		return 0

	case *ir.UnaryExpr:
		_ = r.resolveExpr(n.X)
		if n.Op == "!" {
			n.TypeID = r.typeBool
			return n.TypeID
		}
		n.TypeID = r.typeInt
		return n.TypeID

	case *ir.NilLit:
		n.TypeID = 0
		return 0

	case *ir.CastExpr:
		_ = r.resolveExpr(n.X)
		n.TypeID = r.resolveTypeName(n.Target)
		return n.TypeID

	case *ir.CallExpr:
		// Resolve callee expression for name/member diagnostics.
		r.resolveExpr(n.Callee)
		for _, arg := range n.Args {
			r.resolveExpr(arg)
		}
		// Without function signatures across imports, we don't guess return type.
		n.TypeID = 0
		return 0

	default:
		if e != nil {
			r.errorf(e.NodeSpan(), diag.CodeUnsupported, "unsupported expression %s", e.NodeKind())
		}
		return 0
	}
}

func (r *Resolver) resolveTypeName(t *ir.TypeName) ir.TypeID {
	if t == nil {
		return 0
	}
	id, ok := r.lookupType(t.Name)
	if !ok {
		// Generic debt: accept func/generic/opaque type expressions as unresolved-but-carried.
		// Full type graph binding is not ported yet.
		if strings.HasPrefix(t.Name, "func(") || strings.Contains(t.Name, "<") || strings.Contains(t.Name, ".") {
			t.TypeID = 0
			return 0
		}
		r.errorf(t.Span, diag.CodeTypeError, "unknown type %q", t.Name)
		return 0
	}
	t.TypeID = id
	return id
}

func (r *Resolver) lookupType(name string) (ir.TypeID, bool) {
	for i := range r.types {
		if r.types[i].Name == name {
			return r.types[i].ID, true
		}
	}
	return 0, false
}

func (r *Resolver) declare(name string, kind SymKind, typ ir.TypeID, pos diag.Pos) ir.SymbolID {
	cur := &r.scopes[len(r.scopes)-1]
	if existing, ok := cur.names[name]; ok {
		r.errorf(pos, diag.CodeNameError, "duplicate %s %q (already declared as %s)", kind, name, r.symbolKind(existing))
		return existing
	}
	id := r.alloc.Symbol()
	r.syms = append(r.syms, Symbol{ID: id, Kind: kind, Name: name, Type: typ, Span: pos})
	cur.names[name] = id
	return id
}

func (r *Resolver) lookup(name string) (ir.SymbolID, bool) {
	for i := len(r.scopes) - 1; i >= 0; i-- {
		if id, ok := r.scopes[i].names[name]; ok {
			return id, true
		}
	}
	return 0, false
}

func (r *Resolver) pushScope() { r.scopes = append(r.scopes, newScope()) }
func (r *Resolver) popScope()  { r.scopes = r.scopes[:len(r.scopes)-1] }

func (r *Resolver) symbolType(id ir.SymbolID) ir.TypeID {
	for i := range r.syms {
		if r.syms[i].ID == id {
			return r.syms[i].Type
		}
	}
	return 0
}

func (r *Resolver) symbolKind(id ir.SymbolID) SymKind {
	for i := range r.syms {
		if r.syms[i].ID == id {
			return r.syms[i].Kind
		}
	}
	return SymInvalid
}

func (r *Resolver) setSymbolType(id ir.SymbolID, typ ir.TypeID) {
	for i := range r.syms {
		if r.syms[i].ID == id {
			r.syms[i].Type = typ
			return
		}
	}
}

func (r *Resolver) typeName(id ir.TypeID) string {
	for i := range r.types {
		if r.types[i].ID == id {
			return r.types[i].Name
		}
	}
	return fmt.Sprintf("type#%d", id)
}

func (r *Resolver) checkAssignable(dst, src ir.TypeID, pos diag.Pos, what string) {
	if dst == 0 || src == 0 {
		return
	}
	if dst == src {
		return
	}
	// allow alias compatibility (minimal)
	if r.isAssignableCompatible(dst, src) {
		return
	}
	r.errorf(pos, diag.CodeTypeError, "%s: expected %s, got %s", what, r.typeName(dst), r.typeName(src))
}

func (r *Resolver) isAssignableCompatible(dst, src ir.TypeID) bool {
	d := r.typeByID(dst)
	s := r.typeByID(src)
	if d == nil || s == nil { return false }
	// alias -> underlying
	if d.Kind == TypeAlias && d.Underlying != 0 && r.isAssignableCompatible(d.Underlying, src) { return true }
	if s.Kind == TypeAlias && s.Underlying != 0 && r.isAssignableCompatible(dst, s.Underlying) { return true }
	// builtin name match
	if d.Kind == TypeBuiltin && s.Kind == TypeBuiltin && d.Name == s.Name { return true }
	// nil (src==0 handled above) ; component ref accepts nil-like (handled by src==0)
	return false
}

func (r *Resolver) typeByID(id ir.TypeID) *Type {
	for i := range r.types {
		if r.types[i].ID == id { return &r.types[i] }
	}
	return nil
}

func (r *Resolver) errorf(pos diag.Pos, code diag.Code, format string, args ...any) {
	r.diags = append(r.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Code:     code,
		Pos:      pos,
		Message:  fmt.Sprintf(format, args...),
	})
}
