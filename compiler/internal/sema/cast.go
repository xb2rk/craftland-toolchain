package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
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
// the bindCast branches on operand shape all over (literal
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
// (Literal for FormLiteral — the frontend-parsed typed value;
// Enum* for FormEnumValue;
// CtorTarget/HasCtor for a FormRuntime operand that is a fresh
// stock-library collection-constructor call (List.fcc/Map.fcc
// New, any alias spelling; value.Call.Target) —
// unlike the Ref god-struct this is a small input descriptor
// constructed by sema itself, never a stored node payload.
type ValueForm struct {
	Kind         ValueFormKind
	Literal      dialect.LiteralValue
	EnumBase     dialect.BuiltinType
	HasEnumBase  bool
	EnumIsString bool
	// EnumEditor marks an editor-origin enum item: stock
	// allows editor enum items to cast to entity views
	// regardless of declared carrier (probes 2026-12-30).
	EnumEditor bool
	// Composite marks a composite literal operand
	// (vector/list/tuple literal syntax): stock rejects
	// every cast of those (matrix probes 2026-12-30), so
	// the cast core owns the gate.
	Composite bool
	// BitwiseFailed marks an invalid-typed value whose
	// root failure is a bitwise/shift fold (stock emits
	// the assignment-shaped fold diag per offending
	// operand and no decl-init Nil cascade follows).
	BitwiseFailed bool
	CtorTarget    SymbolID
	HasCtor       bool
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

// LiteralValue classifies a literal operand with its typed
// value.
func LiteralValue(h TypeHandle, v dialect.LiteralValue) CastValue {
	return CastValue{Type: h, Form: ValueForm{Kind: FormLiteral, Literal: v}}
}

// NilCastValue is the nil operand (no type).
func NilCastValue() CastValue {
	return CastValue{Form: ValueForm{Kind: FormNil}}
}

// EnumItemValue classifies a resolved enum-item operand. base is
// the item's declared carrier when the enum declares one;
// isString marks string-carrier items without a named base.
func EnumItemValue(h TypeHandle, base dialect.BuiltinType, hasBase, isString, editor bool) CastValue {
	return CastValue{Type: h, Form: ValueForm{
		Kind: FormEnumValue, EnumBase: base, HasEnumBase: hasBase, EnumIsString: isString,
		EnumEditor: editor,
	}}
}

// CastResult is the cast decision. When HasLiteralZero is set,
// the literal reads the zero slot of LiteralZero instead of
// its written text;
// otherwise a literal operand keeps its text. Reject is the
// typed failure class when OK is false (CastRejectGeneric
// when no distinct stock code exists).
type CastResult struct {
	OK             bool
	Rule           CastRuleID
	Reject         CastReject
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
// contract runner. The order is bindCast's check order;
// reordering rows changes which rule a legal cast reports, so
// tests pin rule IDs.
var castRules = []contract.Row[castCtx, CastResult]{
	{Rule: contract.Rule{ID: string(RuleCastDeclared), Why: "same declared type, nominal parent, or enum element type either side (declarationValueAssignable)", Source: "bind/binding_types.go bindCast"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastDeclared(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastEnumValue), Why: "enum item flows to its carrier (named base, else string/int)", Source: "bind/binding_types.go enumAssignableTo"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastEnumValue(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastEnumScalar), Why: "enum storage carrier (int/string) either direction; enum item to string", Source: "bind/binding_types.go enumCast"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastEnumScalar(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastEntity), Why: "runtime value or enum item asserted to an entity view whose component exists", Source: "bind/binding_types.go entityCast"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastEntity(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastEnumAccepts), Why: "builtin enum [accept T]: T nominally accepts the value (or its element type)", Source: "bind/enums.go enumAcceptsValue"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastEnumAccepts(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastRuntimeTarget), Why: "runtime value may be cast to a runtime-cast target shape", Source: "bind/binding_types.go runtimeCastTarget"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastRuntimeTarget(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastTuple), Why: "stock casts to tuples only from object or List<object>", Source: "bind/binding_types.go tupleCastAllowed"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastTuple(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastNil), Why: "nil casts when the target is in the basic-literal target set", Source: "bind/binding_types.go bindCast nil branch"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastNil(x.reg, x.target, x.value) }},
	{Rule: contract.Rule{ID: string(RuleCastLiteral), Why: "literal casts: int->int64 parsed, cross-scalar reads target zero slot, else target carrier zero slot", Source: "bind/binding_types.go bindLiteralCast"}, Try: func(x castCtx) (CastResult, bool) { return ruleCastLiteral(x.reg, x.target, x.value) }},
}

// cast decides whether value may be cast to target, reporting
// the first accepting rule in table order. The editor-snapshot
// enum rule of (editorEnumCast, needs JSON-only editor enum
// storage) is not represented: editor enums declared in parsed
// files resolve through the registry and are covered by the
// declared/enum-scalar rules; snapshot-only enums join with
// the wire-ID metadata work.
func (r *Registry) cast(target TypeHandle, value CastValue) CastResult {
	rejected := func() CastResult {
		return CastResult{Reject: castRejectKind(r, target, value)}
	}
	if !target.Valid() {
		return rejected()
	}
	if value.Form.Kind != FormNil && !value.Type.Valid() {
		return rejected()
	}
	if value.Form.Composite {
		return rejected()
	}
	// Broken handles (shadow defines, enums with
	// unresolvable [element]) cast permissively: stock
	// diagnoses only their declarations (probes 2026-12-31).
	if r.isBrokenHandle(target) ||
		(value.Type.Valid() && r.isBrokenHandle(value.Type)) {
		return CastResult{OK: true}
	}
	res, rule, ok := contract.RunOrdered(castCtx{reg: r, target: target, value: value}, castRules)
	if !ok {
		return rejected()
	}
	res.Rule = CastRuleID(rule.ID)
	return res
}

// CastReject classifies why a cast was rejected when the
// reason is presentationally distinct in stock (each maps
// to its own error code): an enum item cast across basic
// types, a literal cast to object, or any non-object source
// cast to a tuple. CastRejectGeneric means no rule accepted
// and no distinct stock code exists. Classification only —
// the verdict is unchanged.
type CastReject int

const (
	CastRejectGeneric CastReject = iota
	CastRejectComponent
	CastRejectTupleSource
	CastRejectEnumDiff
	CastRejectLiteralObject
	CastRejectLiteralList
)

// castRejectKind returns the typed rejection class for a
// cast no rule accepted.
func castRejectKind(r *Registry, target TypeHandle, value CastValue) CastReject {
	tf := r.FactsOf(target)
	// Component targets reject every source with stock's
	// dedicated code, including enum items and literals.
	if tf.NamedOK && tf.Named.Kind == KindComponent {
		return CastRejectComponent
	}
	if tf.NamedOK && tf.Named.Kind == KindTuple {
		return CastRejectTupleSource
	}
	if value.Form.Kind == FormEnumValue {
		enumCarrier, eok := enumItemCarrier(r, value)
		if eok && tf.CarrierOK && enumCarrier != tf.Carrier {
			return CastRejectEnumDiff
		}
	}
	if value.Form.Kind == FormLiteral || value.Form.Kind == FormNil {
		if tf.CarrierOK && tf.Carrier == dialect.BuiltinObject {
			return CastRejectLiteralObject
		}
		if target.Class == TypeList {
			return CastRejectLiteralList
		}
	}
	return CastRejectGeneric
}

// enumItemCarrier resolves an enum item's carrier the way
// ruleCastEnumValue sees it: declared base first, then the
// string marker, then the type's scalar carrier.
func enumItemCarrier(r *Registry, value CastValue) (dialect.BuiltinType, bool) {
	if value.Form.HasEnumBase {
		return value.Form.EnumBase, true
	}
	if value.Form.EnumIsString {
		return dialect.BuiltinString, true
	}
	return r.ScalarCarrier(value.Type)
}

func accept(res CastResult) (CastResult, bool) { res.OK = true; return res, true }

// basicLitTargetOK reports whether a basic scalar literal
// (or nil) may cast to target, per the stock literal-cast
// matrix (probes 2026-12-30, sweep c9/s8): scalar carriers
// int/float/string/bool/color/Type/entity, named enums (via
// their carrier chain), and entity generics accept;
// BigFloat/object/Number/Int64/LocString/Vector3/UUID-define,
// list/map/func and tuple targets reject.
func basicLitTargetOK(r *Registry, target TypeHandle) bool {
	if _, ok := entityGenericArgs(target); ok {
		return true
	}
	carrier, ok := r.ScalarCarrier(target)
	if !ok {
		return false
	}
	switch carrier {
	case dialect.BuiltinInt, dialect.BuiltinFloat, dialect.BuiltinString,
		dialect.BuiltinBool, dialect.BuiltinColor, dialect.BuiltinTypeType,
		dialect.BuiltinEntity, dialect.BuiltinInt64:
		// BuiltinInt64 is core-only here: the Int64 type
		// name does not resolve at program level in
		// either compiler, so program verdicts are
		// unaffected; internally constructed Int64
		// targets keep the zero-slot semantics.
		return true
	}
	return false
}

func ruleCastDeclared(r *Registry, target TypeHandle, value CastValue) (CastResult, bool) {
	if !value.Type.Valid() {
		return CastResult{}, false
	}
	// Tuple targets are governed solely by the tuple row
	// (stock rejects even Pair as Pair; only object and
	// List<object> sources cast to tuples).
	if id, isNamed := namedTarget(target); isNamed && id.Kind == KindTuple {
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

// enumElementHandle resolves a named enum's storage base
// type from its DeclInfo row.
func (r *Registry) enumElementHandle(h TypeHandle) (TypeHandle, bool) {
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok || p.Target.Kind != KindEnum {
		return TypeHandle{}, false
	}
	info, ok := r.infoOf(p.Target)
	if !ok || !info.HasEnumBase {
		return TypeHandle{}, false
	}
	return info.EnumBase, true
}

// enumStorageCarrier is enumScalar: only int/string storage.
// The element handle resolves through defines/aliases to
// its scalar carrier: an enum declared
// [element CustomHudWidgetID] (a define for int) stores as
// int even though the element handle itself is named
// (probe ce12, editor enum→enum cast).
func (r *Registry) enumStorageCarrier(h TypeHandle) (dialect.BuiltinType, bool) {
	elem, ok := r.enumElementHandle(h)
	if !ok {
		return 0, false
	}
	c, ok := r.ScalarCarrier(elem)
	if !ok {
		return 0, false
	}
	if c == dialect.BuiltinInt || c == dialect.BuiltinString {
		return c, true
	}
	return 0, false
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
		// Enum-to-enum casts accept when both sides share
		// the storage carrier (stock probe ce4: project
		// enums E->F accept; editor enums likewise).
		if vc, vok := r.enumStorageCarrier(value.Type); vok {
			if tc, tok := r.enumStorageCarrier(target); tok && tc == vc {
				return accept(CastResult{})
			}
		}
		if tc, ok := scalarCarrierOf(target); ok {
			// Stock enum-literal matrix (probes
			// 2026-12-30): float/BigFloat/object/Type
			// targets accept alongside int/string;
			// bool/color/Vector3/entity/list/tuple reject.
			switch tc {
			case dialect.BuiltinString, dialect.BuiltinFloat,
				dialect.BuiltinBigFloat, dialect.BuiltinObject,
				dialect.BuiltinTypeType:
				return accept(CastResult{})
			}
		}
	}
	return CastResult{}, false
}

func entityGenericArgs(h TypeHandle) ([]TypeHandle, bool) {
	p, ok := h.Payload.(*GenericTypePayload)
	if !ok || h.Class != TypeGeneric || p.Family != dialect.FamilyEntity {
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
	// Enum items cast to entity views only when the enum
	// is editor-origin (EResKeySound/EResSceneMainScene in
	// real projects) or its element/base carrier is entity
	// itself; project int/string enums reject (stock
	// matrix probes 2026-12-30).
	switch value.Form.Kind {
	case FormEnumValue:
		if value.Form.EnumEditor ||
			(value.Form.HasEnumBase && value.Form.EnumBase == dialect.BuiltinEntity) {
			return acceptIf(len(args) == 1 && isComponentHandle(args[0]))
		}
		return CastResult{}, false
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
	if !ok || p.Target.Kind != KindEnum {
		return CastResult{}, false
	}
	if r.acceptsValue(target, value) {
		return accept(CastResult{})
	}
	return CastResult{}, false
}

// acceptsValue reports whether a builtin named decl (enum or
// define) carrying [accept T] decorators accepts arg: T
// nominally accepts the arg type, or the arg enum's element
// type. Stock probe 2026-12-30 gates
// this to return position outside casts: plain assignment,
// call args, and graph-field writes reject the same value.
func (r *Registry) acceptsValue(target TypeHandle, arg CastValue) bool {
	p, ok := target.Payload.(*NamedTypePayload)
	if !ok || p.Target.Module.Origin != OriginBuiltin {
		return false
	}
	info, hasInfo := r.infoOf(p.Target)
	if !hasInfo {
		return false
	}
	for _, accepted := range info.Accepts {
		if r.sameOrNominal(accepted, arg.Type) {
			return true
		}
		if elem, ok := r.enumElementHandle(arg.Type); ok && r.sameOrNominal(accepted, elem) {
			return true
		}
	}
	return false
}

// runtimeCastTarget mirrors runtimeCastTarget over handles:
// scalar carriers,
// List/Map, inline funcs, named alias/enum/funcpoint types, and
// builtin define types (sameBuiltinType(t,t) via mirror pin:
// any builtin-tier define, e.g. UUID: object, is a runtime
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
			return p.Target.Module.Origin == OriginBuiltin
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

func ruleCastNil(r *Registry, target TypeHandle, value CastValue) (CastResult, bool) {
	// Stock nil casts follow the basic-literal target set
	// (probes 2026-12-30): BigFloat/object/Vector3/List/
	// tuple targets reject.
	if value.Form.Kind == FormNil && basicLitTargetOK(r, target) {
		return accept(CastResult{})
	}
	return CastResult{}, false
}
