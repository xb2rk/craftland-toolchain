package sema

import (
	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/dialect"
	"craftland/compiler-v2.5/internal/frontend/ast"
)

// CarrierKind is the storage carrier of an enum (D-021): inferred
// from member literals; mixed carriers are invalid.
type CarrierKind uint8

const (
	CarrierUnknown CarrierKind = iota
	CarrierInt
	CarrierString
	CarrierColor
)

func (c CarrierKind) String() string {
	switch c {
	case CarrierInt:
		return "int"
	case CarrierString:
		return "string"
	case CarrierColor:
		return "color"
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
	for _, m := range members {
		if m.Value == nil {
			continue
		}
		c := literalCarrier(m.Value)
		if c == CarrierUnknown {
			c = CarrierInt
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

func literalCarrier(e ast.Expr) CarrierKind {
	switch v := e.(type) {
	case *ast.LiteralExpr:
		switch v.Kind {
		case ast.LitString:
			return CarrierString
		case ast.LitColor:
			return CarrierColor
		default:
			return CarrierInt
		}
	case *ast.UnaryExpr:
		if v.Op == ast.OpNeg {
			return literalCarrier(v.Value)
		}
	}
	return CarrierUnknown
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
)

// TypeInfo is the resolved type model value (D-022: one model
// shared by defaults, casts, and assignability checks).
type TypeInfo struct {
	Class        TypeClass
	Name         string // spelling for unresolved/reserved names
	Scalar       dialect.ScalarKind
	ColorCarrier bool
	Symbol       *Symbol // resolved declaration, nil for reserved scalars
	GenericBase  string  // "List" | "Map" | "entity"
	Args         []TypeInfo
	Func         *ast.FuncTypeRef
	AliasOp      ast.AliasOp
	Alternatives []TypeInfo
}

// reservedScalars maps type-reserved spellings (GRAMMAR §9.1) to
// dialect scalars. Color/vector spellings have no dialect scalar
// and report ScalarUnknown with ClassScalar only for Color via
// ColorCarrier; vectors are named classes.
var reservedScalars = map[string]dialect.ScalarKind{
	"object": dialect.ScalarObject,
	"bool":   dialect.ScalarBool,
	"int":    dialect.ScalarInt,
	"int64":  dialect.ScalarInt,
	"float":  dialect.ScalarFloat,
	"string": dialect.ScalarString,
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
		return TypeInfo{Class: ClassFunc, Name: "func", Func: tr.Func}
	case ast.TypeGeneric:
		info := TypeInfo{Class: ClassGeneric, GenericBase: tr.Name, Name: tr.Name}
		for _, arg := range tr.Args {
			info.Args = append(info.Args, ix.classify(fileID, arg, depth+1, visiting))
		}
		return info
	}
	name := tr.Name
	if name == "" {
		return TypeInfo{Class: ClassUnknown}
	}
	// Reserved scalars resolve without the registry.
	if dt.Qualifier == "" {
		if sc, ok := reservedScalars[name]; ok {
			return TypeInfo{Class: ClassScalar, Name: name, Scalar: sc}
		}
		if name == "Color" {
			return TypeInfo{Class: ClassScalar, Name: name, Scalar: dialect.ScalarUnknown, ColorCarrier: true}
		}
	}
	res := ix.ResolveType(fileID, dt.Qualifier, name)
	if !res.Found || res.Symbol == nil {
		return TypeInfo{Class: ClassUnknown, Name: name}
	}
	sym := res.Symbol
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
		return TypeInfo{Class: ClassNamed, Name: name, Scalar: sc, ColorCarrier: isColor, Symbol: sym}
	case KindAlias:
		if visiting[sym.ID] {
			return TypeInfo{Class: ClassUnknown, Name: name}
		}
		visiting[sym.ID] = true
		defer delete(visiting, sym.ID)
		return ix.classifyAlias(fileID, sym.Alias, depth+1, visiting, sym)
	default:
		return TypeInfo{Class: ClassNamed, Name: name, Symbol: sym}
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
		return a.Scalar == b.Scalar && a.ColorCarrier == b.ColorCarrier
	case ClassNamed:
		if a.Symbol != nil && b.Symbol != nil {
			return a.Symbol.ID == b.Symbol.ID
		}
		return a.Symbol == nil && b.Symbol == nil && a.Name == b.Name
	case ClassGeneric:
		if a.GenericBase != b.GenericBase || len(a.Args) != len(b.Args) {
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
	}
	return false
}

// HasZeroValue reports whether a value of this type has a zero
// (D-022 localDefault/nilCastDefault sharing).
func (t TypeInfo) HasZeroValue() bool { return t.Class != ClassUnknown }

// ZeroIsNil reports whether the zero value is nil (reference-like
// types) rather than a scalar zero.
func (t TypeInfo) ZeroIsNil() bool {
	switch t.Class {
	case ClassScalar:
		return false
	case ClassGeneric:
		return t.GenericBase == "List" || t.GenericBase == "Map"
	case ClassNamed:
		if t.Symbol != nil && t.Symbol.ID.Kind == KindEnum {
			return false
		}
		return true
	case ClassAlias:
		for _, alt := range t.Alternatives {
			if !alt.ZeroIsNil() {
				return false
			}
		}
		return len(t.Alternatives) > 0
	}
	return false
}
