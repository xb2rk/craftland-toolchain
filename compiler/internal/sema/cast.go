package sema

import (
	"strconv"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// CastRuleID names one acceptance rule of the cast matrix.
// Fixtures are named by rule ID; diagnostics in later checker
// families will carry it verbatim.
type CastRuleID string

const (
	RuleCastDeclared      CastRuleID = "cast-declared"
	RuleCastEnumValue     CastRuleID = "cast-enum-value"
	RuleCastEnumScalar    CastRuleID = "cast-enum-scalar"
	RuleCastEntity        CastRuleID = "cast-entity"
	RuleCastEnumAccepts   CastRuleID = "cast-enum-accepts"
	RuleCastRuntimeTarget CastRuleID = "cast-runtime-target"
	RuleCastTuple         CastRuleID = "cast-tuple"
	RuleCastNil           CastRuleID = "cast-nil"
	RuleCastLiteral       CastRuleID = "cast-literal"
)

// ValueFormKind classifies how the cast operand was produced.
// V1's bindCast branches on operand shape all over (literal
// text, Enum payload, IsNil, HasRuntimeValue); the checker
// families classify once at operand construction and cast
// rules switch on this typed form instead.
type ValueFormKind uint8

const (
	// FormRuntime is any operand carrying a runtime value
	// (symbol, call, property, graph field, collection read,
	// operator, entity reference). It is the zero value so an
	// unclassified checked operand defaults to it.
	FormRuntime ValueFormKind = iota
	FormLiteral
	FormNil
	FormEnumValue
)

func (k ValueFormKind) String() string {
	switch k {
	case FormRuntime:
		return "runtime"
	case FormLiteral:
		return "literal"
	case FormNil:
		return "nil"
	case FormEnumValue:
		return "enum_value"
	}
	return "unknown"
}

// ValueForm is the operand-shape facts cast rules need beyond
// the operand's type. Only the fields for Kind are meaningful
// (LiteralText for FormLiteral; Enum* for FormEnumValue;
// CtorTarget/HasCtor for a FormRuntime operand that is a fresh
// stock-library collection-constructor call (List.fcc/Map.fcc
// New, any alias spelling; V1 value.Call.Target) —
// unlike V3's Ref god-struct this is a small input descriptor
// constructed by sema itself, never a stored node payload.
type ValueForm struct {
	Kind         ValueFormKind
	LiteralText  string
	EnumBase     dialect.BuiltinType
	HasEnumBase  bool
	EnumIsString bool
	CtorTarget   SymbolID
	HasCtor      bool
}

// CastValue is one cast operand: resolved type + form.
type CastValue struct {
	Type TypeHandle
	Form ValueForm
}

// RuntimeValue classifies a runtime-carried operand.
func RuntimeValue(h TypeHandle) CastValue {
	return CastValue{Type: h, Form: ValueForm{Kind: FormRuntime}}
}

// LiteralValue classifies a literal operand with its source text.
func LiteralValue(h TypeHandle, text string) CastValue {
	return CastValue{Type: h, Form: ValueForm{Kind: FormLiteral, LiteralText: text}}
}

// NilCastValue is the nil operand (no type).
func NilCastValue() CastValue {
	return CastValue{Form: ValueForm{Kind: FormNil}}
}

// EnumItemValue classifies a resolved enum-item operand. base is
// the item's declared carrier when the enum declares one;
// isString marks string-carrier items without a named base.
func EnumItemValue(h TypeHandle, base dialect.BuiltinType, hasBase, isString bool) CastValue {
	return CastValue{Type: h, Form: ValueForm{
		Kind: FormEnumValue, EnumBase: base, HasEnumBase: hasBase, EnumIsString: isString,
	}}
}

// CastResult is the cast decision. When HasLiteralZero is set,
// the literal reads the zero slot of LiteralZero instead of
// its written text (V1 bindLiteralCast carrier-slot rule);
// otherwise a literal operand keeps its text.
type CastResult struct {
	OK             bool
	Rule           CastRuleID
	LiteralZero    dialect.BuiltinType
	HasLiteralZero bool
}

// castCtx is the per-question input of the cast matrix: the
// registry plus the target/value pair being decided.
type castCtx struct {
	reg    *Registry
	target TypeHandle
	value  CastValue
}

// castRules is the ordered acceptance matrix on the shared
// contract runner. The order is V1 bindCast's check order;
// reordering rows changes which rule a legal cast reports, so
// tests pin rule IDs.
var castRules = []contract.Row[castCtx, CastResult]{
	{Rule: contract.Rule{ID: string(RuleCastDeclared), Why: "same declared type, nominal parent, or enum element type either side (V1 declarationValueAssignable)", Source: "bind/binding_types.go bindCast"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastDeclared(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastEnumValue), Why: "enum item flows to its carrier (named base, else string/int)", Source: "bind/binding_types.go enumAssignableTo"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastEnumValue(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastEnumScalar), Why: "enum storage carrier (int/string) either direction; enum item to string", Source: "bind/binding_types.go enumCast"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastEnumScalar(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastEntity), Why: "runtime value or enum item asserted to an entity view whose component exists", Source: "bind/binding_types.go entityCast"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastEntity(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastEnumAccepts), Why: "builtin enum [accept T]: T nominally accepts the value (or its element type)", Source: "bind/enums.go enumAcceptsValue"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastEnumAccepts(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastRuntimeTarget), Why: "runtime value may be cast to a runtime-cast target shape", Source: "bind/binding_types.go runtimeCastTarget"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastRuntimeTarget(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastTuple), Why: "stock casts to tuples only from object or List<object>", Source: "bind/binding_types.go tupleCastAllowed"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastTuple(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastNil), Why: "nil casts to any valid target (default via NilCastDefault)", Source: "bind/binding_types.go bindCast nil branch"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastNil(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastLiteral), Why: "literal casts: int->int64 parsed, cross-scalar reads target zero slot, else target carrier zero slot", Source: "bind/binding_types.go bindLiteralCast"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastLiteral(x.reg, x.target, x.value) }},
}

// Cast decides whether value may be cast to target, reporting
// the first accepting rule in table order. The editor-snapshot
// enum rule of V1 (editorEnumCast, needs JSON-only editor enum
// storage) is not represented: editor enums declared in parsed
// files resolve through the registry and are covered by the
// declared/enum-scalar rules; snapshot-only enums join with
// the wire-ID metadata work.
func (r *Registry) Cast(target TypeHandle, value CastValue) CastResult {
	if !target.Valid() {
		return CastResult{}
	}
	if value.Form.Kind != FormNil && !value.Type.Valid() {
		return CastResult{}
	}
	res, rule, ok := contract.RunOrdered(castCtx{reg: r, target: target, value: value}, castRules)
	if !ok {
		return CastResult{}
	}
	res.Rule = CastRuleID(rule.ID)
	return res
}

// Castable reports whether the cast is accepted (any rule).
func (r *Registry) Castable(target TypeHandle, value CastValue) bool {
	return r.Cast(target, value).OK
}

func accept(res CastResult) (CastResult, bool) { res.OK = true; return res, true }

func ruleCastDeclared(r *Registry, target TypeHandle, value CastValue) (CastResult, bool) {
	if !value.Type.Valid() {
		return CastResult{}, false
	}
	if r.sameOrNominal(target, value.Type) {
		return accept(CastResult{})
	}
	if elem, ok := r.enumElementHandle(value.Type); ok && r.sameOrNominal(target, elem) {
		return accept(CastResult{})
	}
	if elem, ok := r.enumElementHandle(target); ok && r.sameOrNominal(elem, value.Type) {
		return accept(CastResult{})
	}
	return CastResult{}, false
}

func (r *Registry) sameOrNominal(want, actual TypeHandle) bool {
	return SameType(want, actual) || r.sameMirrorNamed(want, actual) || r.nominalAssignable(want, actual)
}

// enumElementHandle resolves a named enum's storage base type.
func (r *Registry) enumElementHandle(h TypeHandle) (TypeHandle, bool) {
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok || p.Target.Kind != KindEnum {
		return TypeHandle{}, false
	}
	d, ok := r.declOf(p.Target).(*ast.EnumDecl)
	if !ok {
		return TypeHandle{}, false
	}
	return r.enumBaseHandle(d, moduleOf(p.Target))
}

// enumStorageCarrier is V1 enumScalar: only int/string storage.
func (r *Registry) enumStorageCarrier(h TypeHandle) (dialect.BuiltinType, bool) {
	elem, ok := r.enumElementHandle(h)
	if !ok {
		return 0, false
	}
	p, ok := elem.Payload.(*ScalarTypePayload)
	if !ok || elem.Class != TypeScalar {
		return 0, false
	}
	if p.Carrier == dialect.BuiltinInt || p.Carrier == dialect.BuiltinString {
		return p.Carrier, true
	}
	return 0, false
}

func scalarCarrierOf(h TypeHandle) (dialect.BuiltinType, bool) {
	p, ok := h.Payload.(*ScalarTypePayload)
	if !ok || h.Class != TypeScalar {
		return 0, false
	}
	return p.Carrier, true
}

func ruleCastEnumValue(_ *Registry, target TypeHandle, value CastValue) (CastResult, bool) {
	if value.Form.Kind != FormEnumValue {
		return CastResult{}, false
	}
	carrier, ok := scalarCarrierOf(target)
	if !ok {
		return CastResult{}, false
	}
	want := dialect.BuiltinInt
	if value.Form.EnumIsString {
		want = dialect.BuiltinString
	}
	if value.Form.HasEnumBase {
		want = value.Form.EnumBase
	}
	if carrier == want {
		return accept(CastResult{})
	}
	return CastResult{}, false
}

func ruleCastEnumScalar(r *Registry, target TypeHandle, value CastValue) (CastResult, bool) {
	if c, ok := r.enumStorageCarrier(value.Type); ok {
		if tc, ok := scalarCarrierOf(target); ok && tc == c {
			return accept(CastResult{})
		}
	}
	if c, ok := r.enumStorageCarrier(target); ok {
		if vc, ok := scalarCarrierOf(value.Type); ok && vc == c {
			return accept(CastResult{})
		}
	}
	if value.Form.Kind == FormEnumValue {
		if tc, ok := scalarCarrierOf(target); ok && tc == dialect.BuiltinString {
			return accept(CastResult{})
		}
	}
	return CastResult{}, false
}

func entityGenericArgs(h TypeHandle) ([]TypeHandle, bool) {
	p, ok := h.Payload.(*GenericTypePayload)
	if !ok || h.Class != TypeGeneric || p.Family != "entity" {
		return nil, false
	}
	return p.Args, true
}

func isComponentHandle(h TypeHandle) bool {
	p, ok := h.Payload.(*NamedTypePayload)
	return ok && p.Target.Kind == KindComponent
}

func ruleCastEntity(_ *Registry, target TypeHandle, value CastValue) (CastResult, bool) {
	args, ok := entityGenericArgs(target)
	if !ok {
		return CastResult{}, false
	}
	switch value.Form.Kind {
	case FormEnumValue:
		return acceptIf(len(args) == 1 && isComponentHandle(args[0]))
	case FormRuntime:
		if len(args) == 0 {
			return accept(CastResult{})
		}
		return acceptIf(len(args) == 1 && isComponentHandle(args[0]))
	}
	return CastResult{}, false
}

func acceptIf(ok bool) (CastResult, bool) {
	if !ok {
		return CastResult{}, false
	}
	return accept(CastResult{})
}

func ruleCastEnumAccepts(r *Registry, target TypeHandle, value CastValue) (CastResult, bool) {
	p, ok := target.Payload.(*NamedTypePayload)
	if !ok || p.Target.Kind != KindEnum || p.Target.Origin != OriginBuiltin {
		return CastResult{}, false
	}
	d, ok := r.declOf(p.Target).(*ast.EnumDecl)
	if !ok {
		return CastResult{}, false
	}
	from := moduleOf(p.Target)
	for _, dec := range d.Decorators {
		if dec.Kind != ast.DecoratorAccept {
			continue
		}
		for _, dt := range dec.Types {
			accepted, ok := r.ResolveType(from, dt)
			if !ok {
				continue
			}
			if r.sameOrNominal(accepted, value.Type) {
				return accept(CastResult{})
			}
			if elem, ok := r.enumElementHandle(value.Type); ok && r.sameOrNominal(accepted, elem) {
				return accept(CastResult{})
			}
		}
	}
	return CastResult{}, false
}

// runtimeCastTarget mirrors V1 runtimeCastTarget over handles:
// scalar carriers (any dialect row — V1's mirror self-check),
// List/Map, inline funcs, named alias/enum/funcpoint types, and
// builtin define types (V1 sameBuiltinType(t,t) via mirror pin:
// any builtin-tier define, e.g. UUID : object, is a runtime
// target). Project defines, tuples, components, and entity
// generics are not runtime targets (entity reaches cast via
// RuleCastEntity).
func runtimeCastTarget(h TypeHandle) bool {
	switch h.Class {
	case TypeScalar, TypeList, TypeMap, TypeFunc:
		return true
	case TypeNamed:
		p := h.Payload.(*NamedTypePayload)
		switch p.Target.Kind {
		case KindAlias, KindEnum, KindFuncPoint:
			return true
		case KindType:
			return p.Target.Origin == OriginBuiltin
		}
	}
	return false
}

func ruleCastRuntimeTarget(_ *Registry, target TypeHandle, value CastValue) (CastResult, bool) {
	if value.Form.Kind != FormRuntime {
		return CastResult{}, false
	}
	if runtimeCastTarget(target) {
		return accept(CastResult{})
	}
	return CastResult{}, false
}

func ruleCastTuple(_ *Registry, target TypeHandle, value CastValue) (CastResult, bool) {
	p, ok := target.Payload.(*NamedTypePayload)
	if !ok || p.Target.Kind != KindTuple {
		return CastResult{}, false
	}
	if c, ok := scalarCarrierOf(value.Type); ok && c == dialect.BuiltinObject {
		return accept(CastResult{})
	}
	if lp, ok := value.Type.Payload.(*ListTypePayload); ok && value.Type.Class == TypeList {
		if c, ok := scalarCarrierOf(lp.Elem); ok && c == dialect.BuiltinObject {
			return accept(CastResult{})
		}
	}
	return CastResult{}, false
}

func ruleCastNil(_ *Registry, _ TypeHandle, value CastValue) (CastResult, bool) {
	if value.Form.Kind == FormNil {
		return accept(CastResult{})
	}
	return CastResult{}, false
}

func ruleCastLiteral(r *Registry, target TypeHandle, value CastValue) (CastResult, bool) {
	if value.Form.Kind != FormLiteral {
		return CastResult{}, false
	}
	vc, vok := scalarCarrierOf(value.Type)
	tc, tok := scalarCarrierOf(target)
	if vok && tok {
		// int constant -> int64 keeps its text when it parses.
		if vc == dialect.BuiltinInt && tc == dialect.BuiltinInt64 && parseIntegerLiteral(value.Form.LiteralText) {
			return accept(CastResult{})
		}
		// Cross-scalar constant casts read the target zero slot.
		if (vc == dialect.BuiltinInt || vc == dialect.BuiltinFloat) &&
			(tc == dialect.BuiltinInt || tc == dialect.BuiltinFloat) {
			return accept(CastResult{LiteralZero: tc, HasLiteralZero: true})
		}
	}
	// Any other literal reads the target carrier's zero slot
	// when the target has a scalar carrier chain (V1 E-021).
	if carrier, ok := r.ScalarCarrier(target); ok {
		return accept(CastResult{LiteralZero: carrier, HasLiteralZero: true})
	}
	return CastResult{}, false
}

// parseIntegerLiteral mirrors V1 syntax.ParseIntegerLiteral:
// base-0 parse, falling back to base-10 (leading-zero decimals).
func parseIntegerLiteral(text string) bool {
	if _, err := strconv.ParseInt(text, 0, 64); err == nil {
		return true
	}
	_, err := strconv.ParseInt(text, 10, 64)
	return err == nil
}
