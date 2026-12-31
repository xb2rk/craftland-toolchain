package sema

import (
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
)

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
	if isStringScalar(expected) {
		return true
	}
	// object is the nominal top type.
	if isObjectTop(expected) {
		return true
	}
	// (no Property special-case: stock rejects Property<->concrete mismatch;
	// oracle S011/S015 emit AssignmentTypeNotMatch diagnostics.)
	// operandAssignable (V1 binding_types.go:151-160): root entity
	// targets accept any entity value; Number accepts numberType.
	if rootEntityType(expected) && isEntityLike(actual) {
		return true
	}
	if expected.Builtin == dialect.BuiltinNumber {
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
	// Reverse nominal direction removed (D-10): V1 checks only
	// nominalAssignable(actual -> expected) (source_types.go:183-190).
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
	// Stock collection constructors (List.New/Map.New) fit any
	// expected container of the same family (D-9, V1
	// collectionConstructorFits); provenance rides on the TypeInfo.
	if actual.CtorFamily != ast.FamilyNone && expected.Class == ClassGeneric && expected.Family == actual.CtorFamily {
		return true
	}
	// Collections: elementwise strict inside the container. Family
	// must match before the bare-empty shortcut (D-8).
	if actual.Class == ClassGeneric && expected.Class == ClassGeneric {
		if actual.Family != expected.Family {
			return false
		}
		if len(actual.Args) == 0 {
			return true // bare empty composite, expected-driven elsewhere
		}
		if len(actual.Args) != len(expected.Args) {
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

// rootEntityComponentName is the mirror-data spelling of the root
// entity component (StdLibrary.fcc component "Entity", wire ID 10 —
// distinct from the builtin `entity` type keyword, ID 240). It is
// the single boundary where this mirror name is compared; removing
// it produced 101-1106 false type_mismatch diags on stock corpora
// (entity<T> vs entity<Entity> targets).
const rootEntityComponentName = dialect.ThisEntityOwner

func rootEntityType(t TypeInfo) bool {
	if t.Class == ClassNamed && t.Builtin == dialect.BuiltinEntity {
		return true
	}
	if t.Class == ClassGeneric && t.Family == ast.FamilyEntity && len(t.Args) == 1 {
		arg := t.Args[0]
		if arg.Builtin == dialect.BuiltinEntity {
			return true
		}
		return arg.Symbol != nil && arg.Symbol.ID.Name == rootEntityComponentName
	}
	return false
}

// wirePin returns the pinned wire ID for a builtin type from the
// dialect vocabulary table (single source shared with toolchain
// mirror validation).
func wirePin(b dialect.BuiltinType) int64 {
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
func (ix *Index) wireIDOf(t TypeInfo) (int64, bool) {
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
	if t.Class == ClassFunc {
		return true // inline func-point type (named ones fall through)
	}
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
// entity-like actual. Bare thisEntity/globalEntity currently
// classify as the builtin entity type (see check_expr.go); explicit
// generic postfix (thisEntity<T>/globalEntity<T> or entityVar<T>)
// flows through the same entity-like rule.
func (ix *Index) entityAssignable(expected, actual TypeInfo) bool {
	if !isEntityLike(actual) {
		return false
	}
	want := entityComponentName(expected)
	if want == "" {
		// Bare entity or named entity target.
		return isEntityLike(expected)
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
