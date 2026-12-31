package sema

import (
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
)

// CarrierKind is the storage carrier of an enum (D-021): inferred
// from member literals; mixed carriers are invalid.
type CarrierKind uint8

const (
	CarrierUnknown CarrierKind = iota
	CarrierInt
	CarrierString
	CarrierColor
	CarrierBool
	CarrierFloat
	CarrierVector
)

func (c CarrierKind) String() string {
	switch c {
	case CarrierInt:
		return "int"
	case CarrierString:
		return "string"
	case CarrierColor:
		return "Color"
	case CarrierBool:
		return "bool"
	case CarrierFloat:
		return "float"
	case CarrierVector:
		return "vector"
	}
	return "unknown"
}

// EnumCarrier infers the carrier of an enum from its member values.
// Rules (D-021): string literals -> string carrier, color literals
// -> Color carrier, numeric/other literals -> int carrier; all
// members must agree (mixed returns ok=false); an enum with no
// valued members defaults to int. A leading unary minus is looked
// through (negative int members).
func EnumCarrier(members []ast.EnumMember) (CarrierKind, bool) {
	carrier := CarrierUnknown
	vectorHead := ""
	for _, m := range members {
		if m.Value == nil {
			continue
		}
		c, head := literalCarrier(m.Value)
		if c == CarrierUnknown {
			c = CarrierInt
		}
		if c == CarrierVector {
			if vectorHead == "" {
				vectorHead = head
			} else if vectorHead != head {
				return CarrierUnknown, false
			}
		}
		if carrier == CarrierUnknown {
			carrier = c
		} else if carrier != c {
			return CarrierUnknown, false
		}
	}
	if carrier == CarrierUnknown {
		return CarrierInt, true
	}
	return carrier, true
}

// literalCarrier classifies a member literal by its typed AST
// node (V1 carrier descriptors match literal text; the typed AST
// makes text matching unnecessary). It also returns the vector
// head for vector literals so mixed Vector2/Vector3 members are
// rejected as mixed carriers.
func literalCarrier(e ast.Expr) (CarrierKind, string) {
	switch v := e.(type) {
	case *ast.LiteralExpr:
		switch v.Kind {
		case ast.LitString:
			return CarrierString, ""
		case ast.LitColor:
			return CarrierColor, ""
		case ast.LitBool:
			return CarrierBool, ""
		case ast.LitFloat, ast.LitImag:
			return CarrierFloat, ""
		default:
			return CarrierInt, ""
		}
	case *ast.VectorLitExpr:
		return CarrierVector, v.Head
	case *ast.UnaryExpr:
		if v.Op == ast.OpNeg {
			return literalCarrier(v.Value)
		}
	}
	return CarrierUnknown, ""
}

// carrierScalar maps an enum carrier to a dialect scalar kind.
// Color carrier has no dialect scalar; it reports ScalarInt storage
// with ColorCarrier=true on the TypeInfo instead.
func carrierScalar(c CarrierKind) (dialect.ScalarKind, bool) {
	switch c {
	case CarrierString:
		return dialect.ScalarString, false
	case CarrierColor:
		return dialect.ScalarInt, true
	case CarrierBool:
		return dialect.ScalarBool, false
	case CarrierFloat:
		return dialect.ScalarFloat, false
	case CarrierVector:
		return dialect.ScalarUnknown, false
	default:
		return dialect.ScalarInt, false
	}
}

// TypeClass classifies a resolved type.
type TypeClass uint8

const (
	ClassUnknown TypeClass = iota
	ClassNamed
	ClassScalar
	ClassGeneric
	ClassFunc
	ClassAlias // union/intersection of alternatives (alias RHS)
	ClassVoid  // no return value (distinct from unknown)
)

// TypeInfo is the resolved type model value (D-022: one model
// shared by defaults, casts, and assignability checks).
type TypeInfo struct {
	Class        TypeClass
	Name         string // spelling for unresolved/reserved names
	Scalar       dialect.ScalarKind
	ColorCarrier bool
	// Builtin tags the type as a dialect builtin vocabulary entry
	// (object/int/BigFloat/...) when it resolves to one; zero for
	// user-declared types. Semantic checks prefer this typed tag
	// over Name spellings.
	Builtin      dialect.BuiltinType
	Symbol       *Symbol           // resolved declaration, nil for reserved scalars
	Family       ast.GenericFamily // List/Map/entity for ClassGeneric
	Args         []TypeInfo
	Func         *ast.FuncTypeRef
	AliasOp      ast.AliasOp
	Alternatives []TypeInfo
	// CtorFamily is set only when this type is the result of the stock
	// List.New/Map.New constructor call (D-9 provenance for strictIn;
	// a plain List<object> variable does not carry it).
	CtorFamily ast.GenericFamily
}

// Display renders the canonical spelling of a resolved type for
// diagnostics (the single place type spellings are produced).
func (t TypeInfo) Display() string {
	switch t.Class {
	case ClassVoid:
		return "void"
	case ClassFunc:
		return "func"
	case ClassGeneric:
		s := t.Family.String()
		if s == "" {
			s = t.Name
		}
		if len(t.Args) > 0 {
			s += "<"
			for i, a := range t.Args {
				if i > 0 {
					s += ", "
				}
				s += a.Display()
			}
			s += ">"
		}
		return s
	case ClassAlias:
		sep := " | "
		if t.AliasOp == ast.AliasAnd {
			sep = " & "
		}
		s := ""
		for i, alt := range t.Alternatives {
			if i > 0 {
				s += sep
			}
			s += alt.Display()
		}
		if s != "" {
			return s
		}
	case ClassScalar, ClassNamed:
		if t.Name != "" {
			return t.Name
		}
	}
	if t.Symbol != nil {
		return t.Symbol.ID.Name
	}
	if t.Name != "" {
		return t.Name
	}
	return "unknown"
}

// isObjectTop reports whether t is the object top type.
func isObjectTop(t TypeInfo) bool {
	return t.Builtin == dialect.BuiltinObject || t.Scalar == dialect.ScalarObject
}

// builtinScalarInfo returns the canonical TypeInfo for builtin
// scalars/carriers that are resolved without registry lookup.
// It is the single constructor for builtin scalar TypeInfo values.
func builtinScalarInfo(bt dialect.BuiltinType) (TypeInfo, bool) {
	switch bt {
	case dialect.BuiltinObject, dialect.BuiltinBool, dialect.BuiltinInt,
		dialect.BuiltinInt64, dialect.BuiltinFloat, dialect.BuiltinString:
		return TypeInfo{Class: ClassScalar, Name: bt.Name(), Scalar: bt.ScalarKind(), Builtin: bt}, true
	case dialect.BuiltinColor:
		return TypeInfo{Class: ClassScalar, Name: bt.Name(), Scalar: dialect.ScalarUnknown, ColorCarrier: true, Builtin: bt}, true
	case dialect.BuiltinTypeType:
		return TypeInfo{Class: ClassScalar, Name: bt.Name(), Scalar: dialect.ScalarUnknown, Builtin: bt}, true
	default:
		return TypeInfo{}, false
	}
}

const maxClassifyDepth = 32

// Classify resolves a domain type as seen from fileID into the
// type model. Unresolvable names yield ClassUnknown (checking
// layers turn that into diagnostics with context).
func (ix *Index) Classify(fileID contract.FileID, dt ast.DomainType) TypeInfo {
	return ix.classify(fileID, dt, 0, map[SymbolID]bool{})
}

func (ix *Index) classify(fileID contract.FileID, dt ast.DomainType, depth int, visiting map[SymbolID]bool) TypeInfo {
	if depth > maxClassifyDepth {
		return TypeInfo{Class: ClassUnknown, Name: dtDisplay(dt)}
	}
	tr := dt.Type
	switch tr.Kind {
	case ast.TypeFunc:
		return TypeInfo{Class: ClassFunc, Func: tr.Func}
	case ast.TypeGeneric:
		fam := tr.Family
		if fam == ast.FamilyNone {
			// Programmatically built TypeRefs may omit Family;
			// derive it from the spelling once, here at the boundary.
			// Programmatic TypeRefs may omit Family; recover it from
			// the typed builtin identity of the spelling (dialect is
			// the single vocabulary source) — no literal switches.
			switch bt, _ := dialect.BuiltinByName(tr.Name); bt {
			case dialect.BuiltinList:
				fam = ast.FamilyList
			case dialect.BuiltinMap:
				fam = ast.FamilyMap
			case dialect.BuiltinEntity:
				fam = ast.FamilyEntity
			}
		}
		info := TypeInfo{Class: ClassGeneric, Family: fam, Name: tr.Name}
		for _, arg := range tr.Args {
			info.Args = append(info.Args, ix.classify(fileID, arg, depth+1, visiting))
		}
		return info
	}
	name := tr.Name
	if name == "" {
		return TypeInfo{Class: ClassUnknown}
	}
	// Reserved scalars resolve without the registry, tagged with
	// their dialect builtin identity (single vocabulary source).
	if dt.Qualifier == "" {
		if bt, ok := dialect.BuiltinByName(name); ok {
			if info, ok := builtinScalarInfo(bt); ok {
				return info
			}
		}
	}
	// Import-alias-as-graph wins over ambient same-name resolution
	// (`entity<HudRebirth>` where HudRebirth aliases a graph module).
	if dt.Qualifier == "" {
		if g, ok := ix.graphOfAlias(fileID, name); ok {
			return TypeInfo{Class: ClassNamed, Name: g.ID.Name, Symbol: g}
		}
	}
	res := ix.ResolveType(fileID, dt.Qualifier, name)
	if !res.Found || res.Symbol == nil {
		return TypeInfo{Class: ClassUnknown, Name: name}
	}
	sym := res.Symbol
	bt, _ := dialect.BuiltinByName(name)
	if sym.TypeRef != nil && sym.TypeRef.Kind == ast.TypeFunc {
		return TypeInfo{Class: ClassFunc, Name: name, Symbol: sym, Func: sym.TypeRef.Func}
	}
	// A defineFuncPointType registers as KindType with Sig set.
	if sym.ID.Kind == KindType && sym.Sig != nil {
		return TypeInfo{Class: ClassFunc, Name: name, Symbol: sym,
			Func: &ast.FuncTypeRef{Async: sym.Async, Sig: *sym.Sig}}
	}
	switch sym.ID.Kind {
	case KindEnum:
		carrier, _ := EnumCarrier(sym.EnumMembers)
		sc, isColor := carrierScalar(carrier)
		return TypeInfo{Class: ClassNamed, Name: name, Scalar: sc, ColorCarrier: isColor, Symbol: sym, Builtin: bt}
	case KindAlias:
		if visiting[sym.ID] {
			return TypeInfo{Class: ClassUnknown, Name: name}
		}
		visiting[sym.ID] = true
		defer delete(visiting, sym.ID)
		return ix.classifyAlias(fileID, sym.Alias, depth+1, visiting, sym)
	default:
		return TypeInfo{Class: ClassNamed, Name: name, Symbol: sym, Builtin: bt}
	}
}

func (ix *Index) classifyAlias(fileID contract.FileID, expr ast.AliasExpr, depth int, visiting map[SymbolID]bool, origin *Symbol) TypeInfo {
	switch e := expr.(type) {
	case *ast.AliasTypeExpr:
		return ix.classify(fileID, e.Type, depth, visiting)
	case *ast.AliasParenExpr:
		return ix.classifyAlias(fileID, e.Inner, depth, visiting, origin)
	case *ast.AliasBinaryExpr:
		left := ix.classifyAlias(fileID, e.Left, depth, visiting, origin)
		right := ix.classifyAlias(fileID, e.Right, depth, visiting, origin)
		return TypeInfo{Class: ClassAlias, Name: origin.ID.Name, Symbol: origin,
			AliasOp: e.Op, Alternatives: []TypeInfo{left, right}}
	}
	return TypeInfo{Class: ClassUnknown}
}

func dtDisplay(dt ast.DomainType) string {
	name := dt.Type.Name
	if dt.Type.Kind == ast.TypeGeneric {
		name += "<...>"
	}
	if dt.Qualifier != "" {
		return dt.Qualifier + "." + name
	}
	return name
}

// IsKnownType reports whether dt resolves to a known type (V1
// isKnownType: the type has a zero value / storage).
func (ix *Index) IsKnownType(fileID contract.FileID, dt ast.DomainType) bool {
	return ix.Classify(fileID, dt).Class != ClassUnknown
}

// SameType reports structural equality of two resolved types:
// named types by symbol identity, generics recursively, scalars
// by kind. Function types compare shallowly (both func class).
func SameType(a, b TypeInfo) bool {
	if a.Class != b.Class {
		return false
	}
	switch a.Class {
	case ClassUnknown:
		return a.Name == b.Name
	case ClassScalar:
		if a.Name != "" && b.Name != "" && a.Name != b.Name {
			return false // int and int64 share a scalar kind but differ
		}
		return a.Scalar == b.Scalar && a.ColorCarrier == b.ColorCarrier
	case ClassNamed:
		if a.Symbol != nil && b.Symbol != nil {
			if a.Symbol.ID == b.Symbol.ID {
				return true
			}
			// Same stock wire ID means same type across tiers
			// (mirror entry vs lib define; V1 sameBuiltinType via
			// namedTypeID equality).
			return a.Symbol.HasWireID && b.Symbol.HasWireID &&
				a.Symbol.WireID != 0 && a.Symbol.WireID == b.Symbol.WireID
		}
		// One side unresolved (e.g. composite head Vector3{...}):
		// no identity either way - spelling equality is NOT identity.
		return false
	case ClassGeneric:
		if a.Family != b.Family || len(a.Args) != len(b.Args) {
			return false
		}
		for i := range a.Args {
			if !SameType(a.Args[i], b.Args[i]) {
				return false
			}
		}
		return true
	case ClassAlias:
		if a.AliasOp != b.AliasOp || len(a.Alternatives) != len(b.Alternatives) {
			return false
		}
		for i := range a.Alternatives {
			if !SameType(a.Alternatives[i], b.Alternatives[i]) {
				return false
			}
		}
		return true
	case ClassFunc:
		return true
	case ClassVoid:
		return true
	}
	return false
}

// NumericDomain classifies a type for operator checks (D-029:
// domains are per-operator, not one shared number list).
type NumericDomain uint8

const (
	DomainNotNumeric NumericDomain = iota
	DomainInt
	DomainInt64
	DomainFloat
	DomainString
	DomainBool
	DomainBigFloat
	DomainNumber
)

// DomainOf classifies t: scalars by spelling (int64 stays distinct
// from int), enum carriers by inferred carrier, aliases by first
// numeric alternative. Generic/composite types are not numeric.
func DomainOf(t TypeInfo) NumericDomain {
	if t.ColorCarrier {
		return DomainNotNumeric // Color carrier is not numeric
	}
	// Typed builtin identity wins over spelling (BigFloat/Number
	// keep their own domains per V1 arithmetic precedence).
	switch t.Builtin {
	case dialect.BuiltinBigFloat:
		return DomainBigFloat
	case dialect.BuiltinNumber:
		return DomainNumber
	case dialect.BuiltinBool:
		return DomainBool
	case dialect.BuiltinInt:
		return DomainInt
	case dialect.BuiltinInt64:
		return DomainInt64
	case dialect.BuiltinFloat:
		return DomainFloat
	case dialect.BuiltinString:
		return DomainString
	}
	switch t.Class {
	case ClassScalar:
		// int64-vs-int distinction rides on t.Builtin (handled by the
		// typed switch above); Scalar is the storage fallback only.
		// No spelling switch: builtinScalarInfo tags Builtin always.
		switch t.Scalar {
		case dialect.ScalarInt:
			return DomainInt
		case dialect.ScalarFloat:
			return DomainFloat
		case dialect.ScalarString:
			return DomainString
		case dialect.ScalarBool:
			return DomainBool
		}
		return DomainNotNumeric
	case ClassNamed:
		if t.Symbol != nil && t.Symbol.ID.Kind == KindEnum {
			switch t.Scalar {
			case dialect.ScalarString:
				return DomainString
			case dialect.ScalarFloat:
				return DomainFloat
			case dialect.ScalarBool:
				return DomainBool
			case dialect.ScalarUnknown:
				return DomainNotNumeric // vector carrier
			default:
				return DomainInt
			}
		}
	case ClassAlias:
		for _, alt := range t.Alternatives {
			if d := DomainOf(alt); d != DomainNotNumeric {
				return d
			}
		}
	}
	return DomainNotNumeric
}

func isNumericDomain(d NumericDomain) bool {
	return d == DomainInt || d == DomainInt64 || d == DomainFloat || d == DomainBigFloat || d == DomainNumber
}

// arithmeticDomain reports whether d is accepted by stock
// arithmetic expressions (V1 numericForArithmetic: int, float,
// Number, BigFloat; int64 only in compound-indexed mode).
func arithmeticDomain(d NumericDomain) bool {
	return d == DomainInt || d == DomainFloat || d == DomainNumber || d == DomainBigFloat
}

func isEntityLike(t TypeInfo) bool {
	if t.Class == ClassGeneric && t.Family == ast.FamilyEntity {
		return true
	}
	if t.Builtin == dialect.BuiltinEntity {
		return true
	}
	return false
}

// --- assignability (port of V1 assignmentCompatibleAtMode) ---

// StrictAssignable reports strict-context assignability (arguments,
// local init; D-028). It is the non-container entry point.
