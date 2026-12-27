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
			switch tr.Name {
			case "List":
				fam = ast.FamilyList
			case "Map":
				fam = ast.FamilyMap
			case "entity":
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
			switch bt {
			case dialect.BuiltinObject, dialect.BuiltinBool, dialect.BuiltinInt,
				dialect.BuiltinInt64, dialect.BuiltinFloat, dialect.BuiltinString:
				return TypeInfo{Class: ClassScalar, Name: name, Scalar: bt.ScalarKind(), Builtin: bt}
			case dialect.BuiltinColor:
				return TypeInfo{Class: ClassScalar, Name: name, Scalar: dialect.ScalarUnknown, ColorCarrier: true, Builtin: bt}
			case dialect.BuiltinTypeType:
				return TypeInfo{Class: ClassScalar, Name: name, Scalar: dialect.ScalarUnknown, Builtin: bt}
			}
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
		// fall back to spelling equality.
		return a.Name != "" && a.Name == b.Name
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
	if t.Name == "BigFloat" {
		return DomainBigFloat
	}
	if t.Name == "Number" {
		return DomainNumber
	}
	switch t.Class {
	case ClassScalar:
		switch t.Name {
		case "int64":
			return DomainInt64
		case "int":
			return DomainInt
		case "float":
			return DomainFloat
		case "string":
			return DomainString
		case "bool":
			return DomainBool
		}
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
	if t.Class == ClassNamed {
		if t.Builtin == dialect.BuiltinEntity || t.Name == "entity" {
			return true
		}
		if t.Symbol != nil && t.Symbol.ID.Name == "entity" {
			return true
		}
	}
	return false
}

// --- assignability (port of V1 assignmentCompatibleAtMode) ---

// StrictAssignable reports strict-context assignability (arguments,
// local init; D-028). It is the non-container entry point.
func (ix *Index) StrictAssignable(actual, expected TypeInfo) bool {
	return ix.strictIn(actual, expected, false)
}

// strictIn mirrors V1 assignmentCompatibleAtMode order:
// operandAssignable/same-type, string clause, alias acceptance,
// strictIDPair by wire ID, component/entity assignability, enum
// carrier acceptance, collection elementwise (inContainer), and
// finally nil against nullableDeclaration.
func (ix *Index) strictIn(actual, expected TypeInfo, inContainer bool) bool {
	if actual.Class == ClassUnknown || expected.Class == ClassUnknown {
		return true
	}
	if SameType(actual, expected) {
		return true
	}
	// Color carrier matches Color in both directions (enum values
	// like QTEColors.Common where expected is Color, and vice versa).
	if actual.ColorCarrier && expected.ColorCarrier {
		return true
	}
	// V1: string target accepts any typed actual (Typ != "").
	if expected.Class == ClassScalar && expected.Name == "string" {
		return true
	}
	// object is the nominal top type.
	if isObjectTop(expected) {
		return true
	}
	// operandAssignable (V1 binding_types.go:151-160): root entity
	// targets accept any entity value; Number accepts numberType.
	if rootEntityType(expected) && isEntityLike(actual) {
		return true
	}
	if expected.Name == "Number" {
		switch DomainOf(actual) {
		case DomainInt, DomainFloat, DomainNumber:
			return true
		}
	}
	// Alias acceptance on either side.
	if expected.Class == ClassAlias {
		for _, alt := range expected.Alternatives {
			if ix.strictIn(actual, alt, inContainer) {
				return true
			}
		}
		return false
	}
	if actual.Class == ClassAlias {
		for _, alt := range actual.Alternatives {
			if ix.strictIn(alt, expected, inContainer) {
				return true
			}
		}
		return false
	}
	if ix.nominalAssignable(expected, actual) {
		return true
	}
	// Reverse nominal direction: expected's define-underlying chain
	// reaching actual (e.g. string into a `define X: string` type
	// such as LocString-family types).
	for _, parent := range ix.nominalParents(expected) {
		if SameType(parent, actual) {
			return true
		}
	}
	// Enum-to-enum with the same carrier.
	if actual.Symbol != nil && expected.Symbol != nil &&
		actual.Symbol.ID.Kind == KindEnum && expected.Symbol.ID.Kind == KindEnum {
		if da, de := DomainOf(actual), DomainOf(expected); da == de && da != DomainNotNumeric {
			return true
		}
	}
	// Enum element type: an enum value whose [element T] type is
	// assignable to expected counts as that T (V1
	// declarationValueAssignable via enumElementType).
	if actual.Symbol != nil && actual.Symbol.ID.Kind == KindEnum && actual.Symbol.ElementType != nil {
		elem := ix.Classify(actual.Symbol.FileID, *actual.Symbol.ElementType)
		if elem.Symbol == nil || elem.Symbol.ID != actual.Symbol.ID {
			if ix.strictIn(elem, expected, inContainer) {
				return true
			}
		}
	}
	if ix.strictIDPair(actual, expected, inContainer) {
		return true
	}
	if ix.entityAssignable(expected, actual) {
		return true
	}
	// Enum carrier acceptance in both directions (V1 enumAcceptsValue
	// and the scalar==carrier clause).
	da, de := DomainOf(actual), DomainOf(expected)
	if expected.Symbol != nil && expected.Symbol.ID.Kind == KindEnum {
		if da != DomainNotNumeric && da == de {
			return true
		}
	}
	if actual.Symbol != nil && actual.Symbol.ID.Kind == KindEnum {
		if de != DomainNotNumeric && da == de {
			return true
		}
	}
	// Collections: elementwise strict inside the container.
	if actual.Class == ClassGeneric && expected.Class == ClassGeneric {
		if len(actual.Args) == 0 {
			return true // bare empty composite, expected-driven elsewhere
		}
		if actual.Family != expected.Family || len(actual.Args) != len(expected.Args) {
			return false
		}
		for i := range actual.Args {
			if !ix.strictIn(actual.Args[i], expected.Args[i], true) {
				return false
			}
		}
		return true
	}
	// nil: into entity/collection targets always (V1
	// operandAssignable last clause), else only nullable decls.
	if actual.Class == ClassScalar && actual.Scalar == dialect.ScalarNil {
		if isEntityLike(expected) {
			return true
		}
		if expected.Class == ClassGeneric && (expected.Family == ast.FamilyList || expected.Family == ast.FamilyMap) {
			return true
		}
		return ix.nullableOf(expected)
	}
	return false
}

func rootEntityType(t TypeInfo) bool {
	if t.Class == ClassNamed && t.Name == "entity" {
		return true
	}
	if t.Class == ClassGeneric && t.Family == ast.FamilyEntity && len(t.Args) == 1 {
		return t.Args[0].Name == "Entity"
	}
	return false
}

// wirePin returns the pinned wire ID for a builtin type from the
// dialect vocabulary table (single source shared with toolchain
// mirror validation).
func wirePin(b dialect.BuiltinType) uint64 {
	id, _ := b.WirePin()
	return id
}

// strictIDPair mirrors V1 strictIDPair wire-ID pairs: BigFloat
// accepts int/int64/float outside containers; float and int64
// accept int; int accepts Type; ScriptID/GraphID accept Static*.
func (ix *Index) strictIDPair(actual, expected TypeInfo, inContainer bool) bool {
	eid, ok := ix.wireIDOf(expected)
	if !ok {
		return false
	}
	aid, aok := ix.wireIDOf(actual)
	if !aok {
		return false
	}
	switch eid {
	case wirePin(dialect.BuiltinBigFloat):
		return !inContainer && (aid == wirePin(dialect.BuiltinInt) || aid == wirePin(dialect.BuiltinInt64) || aid == wirePin(dialect.BuiltinFloat))
	case wirePin(dialect.BuiltinFloat):
		return aid == wirePin(dialect.BuiltinInt)
	case wirePin(dialect.BuiltinInt64):
		return aid == wirePin(dialect.BuiltinInt)
	case wirePin(dialect.BuiltinInt):
		return aid == wirePin(dialect.BuiltinTypeType)
	case wirePin(dialect.BuiltinScriptID):
		return aid == wirePin(dialect.BuiltinStaticScriptID)
	}
	return false
}

// wireIDOf returns the stock wire ID for a type: the symbol's joined
// mirror ID when present, else the mirror table by name, else the
// reserved scalar pin table.
func (ix *Index) wireIDOf(t TypeInfo) (uint64, bool) {
	if t.Symbol != nil && t.Symbol.HasWireID {
		return t.Symbol.WireID, true
	}
	name := t.Name
	if name == "" && t.Symbol != nil {
		name = t.Symbol.ID.Name
	}
	if ix != nil && ix.mirror != nil {
		if id, ok := ix.mirror.TypesByName[name]; ok {
			return id, true
		}
	}
	if bt, ok := dialect.BuiltinByName(name); ok {
		return bt.WirePin()
	}
	return 0, false
}

// nullableOf mirrors V1 nullableDeclaration: Type/Color, alias,
// func-point, tuple and component declarations are nullable; a
// plain type declaration is nullable unless marked [notnull].
func (ix *Index) nullableOf(t TypeInfo) bool {
	if t.Builtin == dialect.BuiltinTypeType || t.Builtin == dialect.BuiltinColor {
		return true
	}
	sym := t.Symbol
	if sym == nil {
		return false
	}
	switch sym.ID.Kind {
	case KindAlias, KindTuple, KindComponent:
		return true
	case KindEnum:
		// Editor-generated resource enums (ERes*) are nullable:
		// nil is the empty resource key (corpus-proven returns).
		return sym.ID.Tier == TierEditor
	case KindType:
		if sym.Sig != nil {
			return true // func-point type
		}
		return !sym.NotNull
	}
	return false
}

// entityComponentName extracts the component argument of an
// entity<T> type (V1 componentName); "" for bare entity.
func entityComponentName(t TypeInfo) string {
	if t.Class != ClassGeneric || t.Family != ast.FamilyEntity || len(t.Args) != 1 {
		return ""
	}
	arg := t.Args[0]
	if arg.Symbol != nil {
		return arg.Symbol.ID.Name
	}
	return arg.Name
}

// entityAssignable mirrors V1 entityComponentAssignable: actual
// entity<A> fits expected entity<W> when A == W or A extends W
// through component bases. A bare entity target accepts any
// entity-like actual; thisEntity/globalEntity classify to
// entity<Entity>/entity<Global> generics, so they flow through
// the same rule.
func (ix *Index) entityAssignable(expected, actual TypeInfo) bool {
	if !isEntityLike(actual) {
		return false
	}
	want := entityComponentName(expected)
	if want == "" {
		// Bare entity or named entity target.
		return expected.Name == "entity" || isEntityLike(expected)
	}
	got := entityComponentName(actual)
	if got == "" {
		return false
	}
	if got == want {
		return true
	}
	return ix.componentExtends(got, want)
}

func (ix *Index) componentExtends(actual, want string) bool {
	seen := map[string]bool{}
	stack := []string{actual}
	for len(stack) > 0 {
		name := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if name == want {
			return true
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		stack = append(stack, ix.compBases[name]...)
	}
	return false
}

// nominalParents follows define-underlying chains (V1
// nominalParents: mirror NominalBases plus visible type decls).
// When the current symbol carries no Domain (e.g. a mirror type),
// the global nominal-base table by name supplies the next link.
func (ix *Index) nominalParents(t TypeInfo) []TypeInfo {
	var out []TypeInfo
	seen := map[SymbolID]bool{}
	cur := t
	for i := 0; i < 16; i++ {
		if cur.Symbol == nil {
			break
		}
		if seen[cur.Symbol.ID] {
			break
		}
		seen[cur.Symbol.ID] = true
		var dom *ast.DomainType
		var domFile contract.FileID
		if cur.Symbol.Domain != nil {
			dom = cur.Symbol.Domain
			domFile = cur.Symbol.FileID
		} else if base, ok := ix.nominalBase[cur.Name]; ok && base != cur.Symbol && base.Domain != nil {
			dom = base.Domain
			domFile = base.FileID
		} else {
			break
		}
		parent := ix.Classify(domFile, *dom)
		out = append(out, parent)
		cur = parent
	}
	return out
}

func (ix *Index) nominalAssignable(want, actual TypeInfo) bool {
	for _, parent := range ix.nominalParents(actual) {
		if SameType(parent, want) {
			return true
		}
	}
	return false
}

// PermissiveAssignable reports return/cast conversion (D-028: the
// permissive direction) - strict rules plus any numeric-to-numeric
// scalar conversion.
func (ix *Index) PermissiveAssignable(actual, expected TypeInfo) bool {
	if ix.strictIn(actual, expected, false) {
		return true
	}
	da, de := DomainOf(actual), DomainOf(expected)
	if isNumericDomain(da) && isNumericDomain(de) {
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
		return t.Scalar == dialect.ScalarObject || t.Scalar == dialect.ScalarNil
	case ClassGeneric:
		return t.Family == ast.FamilyList || t.Family == ast.FamilyMap || t.Family == ast.FamilyEntity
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
