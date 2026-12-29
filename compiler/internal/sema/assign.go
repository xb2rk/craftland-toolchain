package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// IsKnownType reports whether h carries a resolved type that
// can hold a default value (V1 isKnownType). With handles,
// construction is the resolution: a valid handle is known by
// construction (scalar carriers, named decls, collections,
// entity generics, alias and funcpoint names all resolve
// through ResolveType or fail to invalid).
func IsKnownType(h TypeHandle) bool { return h.Valid() }

// LoopIndexType reports whether h may bound a counted loop:
// int, float, and Number only — int64 and BigFloat are
// rejected by stock (V1 type_model.go).
func LoopIndexType(h TypeHandle) bool {
	p, ok := h.Payload.(*ScalarTypePayload)
	if !ok || h.Class != TypeScalar {
		return false
	}
	switch p.Carrier {
	case dialect.BuiltinInt, dialect.BuiltinFloat, dialect.BuiltinNumber:
		return true
	}
	return false
}

// NilCastDefault returns the scalar carrier whose zero value
// (nil as T) produces (V1 nilCastDefault). Reference-like
// types report false; the caller emits nil.
func (r *Registry) NilCastDefault(h TypeHandle) (dialect.BuiltinType, bool) {
	return r.ScalarCarrier(h)
}

// typeFits is the type-to-type core of V1
// assignmentCompatibleAtMode (bind/source_types.go), reached
// only through CompatibleValue:
//
//   - strict identity (SameType);
//   - alias expansion on the want side (V1 aliasAccepts,
//     any/all over the alias expression tree);
//   - function signature equivalence for funcpoint/inline
//     mixes (V1 sameFunctionType);
//   - the strict ID-pair conversions by dialect pin
//     (BigFloat 69 accepts int/int64/float outside containers,
//     float and int64 accept int, int accepts Type,
//     ScriptID accepts StaticScriptID);
//   - string accepts any valid actual (V1 operand branch);
//   - enum values flow to their storage carrier (V1
//     enumScalar branch) and to their [element] type;
//   - nominal inheritance through define parents (V1
//     nominalAssignable);
//   - entity-view relations (root entity, [combine] bases);
//   - collection element assignability, recursed with
//     inContainer=true so the BigFloat pair is blocked inside
//     List/Map (V1 collectionAssignable).
func (r *Registry) typeFits(want, actual TypeHandle, inContainer bool) bool {
	return r.assignable(want, actual, inContainer, false, map[SymbolID]bool{})
}

// CompatKind selects the write-site context for value
// compatibility (Pattern F: one matrix, parameterized).
type CompatKind uint8

const (
	CompatAssign     CompatKind = iota // plain assign/init/tuple-field
	CompatReturn                       // return statement (nil binds the result type)
	CompatCallArg                      // call argument
	CompatGraphField                   // graph-field write (plain or compound)
)

// CompatCtx parameterizes value compatibility by write context.
type CompatCtx struct {
	Kind        CompatKind
	InContainer bool
	Builtin     bool // call: builtin erased-collection rules
	Compound    bool // graph field compound assignment
	Op          ast.BinaryOp
	External    bool // graph field external target
}

// AssignCompat is the plain write context: assignment,
// initializer, tuple field, collection element.
func AssignCompat(inContainer bool) CompatCtx {
	return CompatCtx{Kind: CompatAssign, InContainer: inContainer}
}

// ReturnCompat is the return-statement context. Stock binds a
// nil literal against the declared result type (probe: return
// nil accepted for int/float/bool/enum results alike), so nil
// fits any valid result type here, unlike plain assignment.
func ReturnCompat() CompatCtx {
	return CompatCtx{Kind: CompatReturn}
}

// CallCompat is the call-argument context (V1
// callArgumentAssignable erased-collection rules apply to
// builtin candidates).
func CallCompat(builtin bool) CompatCtx {
	return CompatCtx{Kind: CompatCallArg, Builtin: builtin}
}

// GraphFieldCompat is the graph-field write context, plain or
// compound by op (external editor fields reject all writes).
func GraphFieldCompat(op ast.BinaryOp, compound, external bool) CompatCtx {
	return CompatCtx{Kind: CompatGraphField, Compound: compound, Op: op, External: external}
}

// CompatibleValue reports whether arg may be written to want
// under ctx. Single owner for write-site compatibility (F).
func (r *Registry) CompatibleValue(want TypeHandle, arg CastValue, ctx CompatCtx) bool {
	switch ctx.Kind {
	case CompatGraphField:
		if ctx.External {
			return false
		}
		if arg.Form.Kind == FormNil && !ctx.Compound {
			return r.NilAssignable(want)
		}
		if !arg.Type.Valid() {
			return false
		}
		if !ctx.Compound && r.valueConstructorFits(want, arg) {
			return true
		}
		if !ctx.Compound {
			return r.typeFits(want, arg.Type, ctx.InContainer)
		}
		c, ok := scalarCarrierOf(want)
		if !ok {
			return false
		}
		switch ctx.Op {
		case ast.OpAdd, ast.OpSub, ast.OpMul, ast.OpDiv, ast.OpMod:
			switch c {
			case dialect.BuiltinInt, dialect.BuiltinInt64, dialect.BuiltinFloat,
				dialect.BuiltinNumber, dialect.BuiltinBigFloat:
			default:
				return false
			}
		case ast.OpBitAnd, ast.OpBitOr, ast.OpBitXor, ast.OpShl, ast.OpShr:
			if c != dialect.BuiltinInt {
				return false
			}
		default:
			return false
		}
		result, ok := r.BinaryResultMode(ctx.Op, RuntimeValue(want), arg, true)
		return ok && r.typeFits(want, result, ctx.InContainer)
	case CompatCallArg:
		if r.valueConstructorFits(want, arg) {
			return true
		}
		if arg.Type.Valid() && r.typeFits(want, arg.Type, ctx.InContainer) {
			return true
		}
		if arg.Form.Kind == FormNil && isObjectScalar(want) {
			return true
		}
		if arg.Form.Kind == FormNil && r.NilAssignable(want) {
			return true
		}
		if wf, ok := r.funcSignatureOf(want); ok {
			if arg.Form.Kind == FormNil {
				return true
			}
			if af, ok := r.funcSignatureOf(arg.Type); ok {
				return sameFuncSignature(wf, af)
			}
			return false
		}
		if ctx.Builtin {
			if lp, ok := want.Payload.(*ListTypePayload); ok && want.Class == TypeList && isObjectScalar(lp.Elem) {
				if isNamedKind(arg.Type, KindTuple) {
					return true
				}
				if _, ok := arg.Type.Payload.(*ListTypePayload); ok && arg.Type.Class == TypeList {
					return true
				}
			}
			if mp, ok := want.Payload.(*MapTypePayload); ok && want.Class == TypeMap && isObjectScalar(mp.Key) {
				if _, ok := arg.Type.Payload.(*MapTypePayload); ok && arg.Type.Class == TypeMap {
					return true
				}
			}
		}
		return false
	case CompatReturn:
		if arg.Form.Kind == FormNil {
			return want.Valid()
		}
		if !arg.Type.Valid() {
			return false
		}
		if r.valueConstructorFits(want, arg) {
			return true
		}
		return r.typeFits(want, arg.Type, ctx.InContainer)
	default: // CompatAssign
		if arg.Form.Kind == FormNil {
			return r.NilAssignable(want)
		}
		if !arg.Type.Valid() {
			return false
		}
		if r.valueConstructorFits(want, arg) {
			return true
		}
		return r.typeFits(want, arg.Type, ctx.InContainer)
	}
}

// noStringRule suppresses the want==string branch. Alias leaf
// evaluation passes it set: V1 aliasAccepts checks leaves with
// operandAssignable, which has no string rule, while direct
// assignment (and container element checks, which recurse
// through assignmentCompatibleAtMode) do apply it.
func (r *Registry) assignable(want, actual TypeHandle, inContainer, noStringRule bool, seen map[SymbolID]bool) bool {
	if !want.Valid() || !actual.Valid() {
		return false
	}
	if SameType(want, actual) {
		return true
	}
	// Builtin named parts sharing one mirror ID are the same
	// type (stock deprecated aliases: CustomHudWidgetID/
	// CustomUIWidgetID, PlayerUISwitchType/DefaultUIType;
	// V1 sameBuiltinType). Stock probes P2/P4 (Increment 0).
	if r.sameMirrorNamed(want, actual) {
		return true
	}
	// V1 canAssign top-of-operandAssignable: object accepts any
	// valid actual; Number accepts the numeric carriers.
	// Stock probes P3b/P3c/P5d/P5f widen V1's int/float/Number
	// set with int64 and BigFloat (Number is the numeric union).
	if wp, ok := want.Payload.(*ScalarTypePayload); ok && want.Class == TypeScalar {
		switch wp.Carrier {
		case dialect.BuiltinObject:
			return true
		case dialect.BuiltinNumber:
			if ac, ok := scalarCarrierOf(actual); ok {
				switch ac {
				case dialect.BuiltinInt, dialect.BuiltinInt64, dialect.BuiltinFloat, dialect.BuiltinNumber, dialect.BuiltinBigFloat:
					return true
				}
			}
		}
	}
	// Bare entity accepts any entity-view actual, never the
	// reverse (V1 canAssign rootEntityType rule; Phase 7 stock
	// probe rejected bare -> entity<Comp>).
	if isBareEntity(want) && isEntityGeneric(actual) {
		return true
	}
	// Entity views: entity<Entity> is the root view accepting
	// every entity view (V1 canAssign rootEntityType), and a
	// [combine Base] component view assigns to its base view
	// transitively (V1 entityComponentAssignable). Reverse
	// directions reject.
	if r.entityViewAssignable(want, actual) {
		return true
	}
	// string accepts any valid actual (V1
	// assignmentCompatibleAtMode checks typ=="string" before
	// alias expansion on either side: a binary-alias actual
	// such as StringOrLocString flows to string). Suppressed
	// for alias leaves (noStringRule, see below).
	if wp, ok := want.Payload.(*ScalarTypePayload); ok && !noStringRule && wp.Carrier == dialect.BuiltinString && want.Class == TypeScalar {
		return true
	}
	// Alias on the want side: evaluate the alias expression
	// against the actual type (V1 aliasAccepts).
	if p, ok := want.Payload.(*NamedTypePayload); ok && p.Target.Kind == KindAlias {
		d, ok := r.declOf(p.Target).(*ast.AliasDecl)
		if !ok || seen[p.Target] {
			return false
		}
		seen[p.Target] = true
		defer delete(seen, p.Target)
		return r.aliasAcceptsTypes(d, moduleOf(p.Target), d.Type, actual, inContainer, true, seen)
	}
	// Alias on the actual side: single-leaf aliases expand to
	// their target; binary aliases have no single target type.
	// Cyclic alias pairs fail closed via the same seen guard
	// as the want side (Phase 7 audit: unbounded recursion).
	if p, ok := actual.Payload.(*NamedTypePayload); ok && p.Target.Kind == KindAlias {
		if seen[p.Target] {
			return false
		}
		d, ok := r.declOf(p.Target).(*ast.AliasDecl)
		if !ok {
			return false
		}
		seen[p.Target] = true
		defer delete(seen, p.Target)
		target, ok := r.aliasLeafHandle(d, moduleOf(p.Target))
		if !ok {
			return false
		}
		return r.assignable(want, target, inContainer, noStringRule, seen)
	}
	// Function types compare by signature (V1 sameFunctionType).
	if wf, wok := r.funcSignatureOf(want); wok || isFuncish(actual) {
		af, aok := r.funcSignatureOf(actual)
		return wok && aok && sameFuncSignature(wf, af)
	}
	// Enum value flows to its storage carrier (V1 enumScalar
	// branch); nominal chains reach the same rule through
	// ScalarCarrier on the way to object roots.
	if wp, ok := want.Payload.(*ScalarTypePayload); ok && want.Class == TypeScalar {
		if sc, sok := r.ScalarCarrier(actual); sok && sc == wp.Carrier {
			return true
		}
	}
	// Strict ID-pair conversions by dialect pin.
	if strictIDPair(want, actual, inContainer) {
		return true
	}
	// Nominal inheritance: want appears in actual's parent chain.
	if r.nominalAssignable(want, actual) {
		return true
	}
	// Enum values flow to their element type (V1
	// declarationValueAssignable's enumElementType branch):
	// covers [element T] define targets the scalar-carrier
	// branch above cannot see. The seen guard keeps cyclic
	// element decorators fail-closed.
	if p, ok := actual.Payload.(*NamedTypePayload); ok && p.Target.Kind == KindEnum && !seen[p.Target] {
		if elem, ok := r.enumElementHandle(actual); ok {
			seen[p.Target] = true
			defer delete(seen, p.Target)
			if r.assignable(want, elem, inContainer, noStringRule, seen) {
				return true
			}
		}
	}
	// Collections recurse element-wise inside the container.
	switch wp := want.Payload.(type) {
	case *ListTypePayload:
		ap, ok := actual.Payload.(*ListTypePayload)
		if ok && want.Class == TypeList && actual.Class == TypeList {
			// V1 recurses through assignmentCompatibleAtMode, so
			// the string rule applies to elements too (noStringRule
			// resets to false here, matching that recursion).
			return r.assignable(wp.Elem, ap.Elem, true, false, seen)
		}
	case *MapTypePayload:
		ap, ok := actual.Payload.(*MapTypePayload)
		if ok && want.Class == TypeMap && actual.Class == TypeMap {
			return r.assignable(wp.Key, ap.Key, true, false, seen) &&
				r.assignable(wp.Elem, ap.Elem, true, false, seen)
		}
	}
	return false
}

// aliasAcceptsTypes evaluates an alias expression against the
// actual type: leaves recurse through assignable, "|" is any,
// "&" is all (V1 aliasAccepts accepts()).
func (r *Registry) aliasAcceptsTypes(d *ast.AliasDecl, from Module, expr ast.AliasExpr, actual TypeHandle, inContainer, noStringRule bool, seen map[SymbolID]bool) bool {
	switch e := expr.(type) {
	case *ast.AliasParenExpr:
		return r.aliasAcceptsTypes(d, from, e.Inner, actual, inContainer, noStringRule, seen)
	case *ast.AliasTypeExpr:
		leaf, ok := r.ResolveType(from, e.Type)
		if !ok {
			return false
		}
		return r.assignable(leaf, actual, inContainer, noStringRule, seen)
	case *ast.AliasBinaryExpr:
		left := r.aliasAcceptsTypes(d, from, e.Left, actual, inContainer, noStringRule, seen)
		if e.Op == ast.AliasOr && left {
			return true
		}
		right := r.aliasAcceptsTypes(d, from, e.Right, actual, inContainer, noStringRule, seen)
		if e.Op == ast.AliasOr {
			return right
		}
		return left && right
	}
	return false
}

func isFuncish(h TypeHandle) bool {
	if h.Class == TypeFunc {
		return true
	}
	p, ok := h.Payload.(*NamedTypePayload)
	return ok && p.Target.Kind == KindFuncPoint
}

// funcSignatureOf normalizes an inline func handle or a named
// funcpoint declaration to its signature payload.
func (r *Registry) funcSignatureOf(h TypeHandle) (*FuncTypePayload, bool) {
	if p, ok := h.Payload.(*FuncTypePayload); ok && h.Class == TypeFunc {
		return p, true
	}
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok || p.Target.Kind != KindFuncPoint {
		return nil, false
	}
	d, ok := r.declOf(p.Target).(*ast.DefineFuncPointDecl)
	if !ok {
		return nil, false
	}
	resolved, ok := r.ResolveType(moduleOf(p.Target), ast.DomainType{Type: ast.TypeRef{
		Kind: ast.TypeFunc,
		Func: &ast.FuncTypeRef{Async: d.Async, Sig: d.Sig},
	}})
	if !ok {
		return nil, false
	}
	fp, ok := resolved.Payload.(*FuncTypePayload)
	return fp, ok
}

func sameFuncSignature(a, b *FuncTypePayload) bool {
	return a.Async == b.Async && sameParams(a.Params, b.Params) &&
		a.HasResult == b.HasResult && (!a.HasResult || SameType(a.Result, b.Result))
}

// strictIDPair is the V1 strictIDPair matrix over scalar
// carriers. The rules are semantic (between types), so they
// switch on the dialect carrier identity — never on mirror pin
// numbers, which belong to dialect alone.
func strictIDPair(want, actual TypeHandle, inContainer bool) bool {
	wp, wok := want.Payload.(*ScalarTypePayload)
	ap, aok := actual.Payload.(*ScalarTypePayload)
	if !wok || !aok || want.Class != TypeScalar || actual.Class != TypeScalar {
		return false
	}
	switch wp.Carrier {
	case dialect.BuiltinBigFloat:
		// Stock probe P3a (Increment 0): a Number value also
		// binds to BigFloat (outside containers, like the
		// other V1 pairs); Number does NOT narrow back to
		// int/float/int64 (probes P5a-P5c reject).
		return !inContainer && (ap.Carrier == dialect.BuiltinInt ||
			ap.Carrier == dialect.BuiltinInt64 || ap.Carrier == dialect.BuiltinFloat ||
			ap.Carrier == dialect.BuiltinNumber)
	case dialect.BuiltinFloat, dialect.BuiltinInt64:
		return ap.Carrier == dialect.BuiltinInt
	case dialect.BuiltinInt:
		return ap.Carrier == dialect.BuiltinTypeType
	case dialect.BuiltinScriptID:
		return ap.Carrier == dialect.BuiltinStaticScriptID
	}
	return false
}

// sameMirrorNamed reports whether want and actual are distinct
// stock-named parts joined to the same mirror wire ID (V1
// sameBuiltinType over bind/source_types.go): deprecated stock
// aliases share the mirror ID of their replacement
// (CustomHudWidgetID = CustomUIWidgetID = 325,
// PlayerUISwitchType = DefaultUIType = 247 in
// BuiltinSymbol.json), so stock accepts either spelling where
// the type is expected. Only top-level builtin/editor parts
// carry joined mirror IDs (project parts keep allocator IDs,
// never in wireIDs), the origin must match, and the type/enum
// mirror spaces never cross (V1 kept the TypesByName and
// EnumsByName arms separate).
func (r *Registry) sameMirrorNamed(want, actual TypeHandle) bool {
	wp, wok := want.Payload.(*NamedTypePayload)
	ap, aok := actual.Payload.(*NamedTypePayload)
	if !wok || !aok || wp.Target == ap.Target {
		return false
	}
	wt, at := wp.Target, ap.Target
	if wt.Origin != at.Origin || wt.Owner != "" || at.Owner != "" {
		return false
	}
	if (wt.Kind == KindEnum) != (at.Kind == KindEnum) {
		return false
	}
	switch wt.Kind {
	case KindType, KindEnum, KindTuple, KindComponent:
	default:
		return false
	}
	wid, ok := r.WireID(wt)
	if !ok {
		return false
	}
	aid, ok := r.WireID(at)
	return ok && aid == wid
}

// nominalAssignable reports whether want appears in actual's
// nominal parent chain (V1 nominalParents over define decls).
func (r *Registry) nominalAssignable(want, actual TypeHandle) bool {
	seen := map[SymbolID]bool{}
	cur := actual
	for {
		p, ok := cur.Payload.(*NamedTypePayload)
		if !ok || seen[p.Target] {
			return false
		}
		seen[p.Target] = true
		parent, ok := r.nominalParentHandle(cur)
		if !ok {
			return false
		}
		if SameType(parent, want) {
			return true
		}
		cur = parent
	}
}

// NilAssignable reports whether nil may be assigned to a
// target of type want (V1 nullableDeclaration): string, Type,
// Color, and object carriers, aliases, function types,
// tuples, and components are nullable; a define type is
// nullable unless declared [notnull]; enums and numeric/bool
// scalars are not.
// Phase 7 stock probe adds: entity generics (bare and <T>)
// and List/Map collections accept nil (V1 operandAssignable
// isEntity/collection nil branch). The object carrier also
// accepts nil: V1 canAssign's object rule fires before the
// nullable check (want=="object" wins even for nil operands).
func (r *Registry) NilAssignable(want TypeHandle) bool {
	if !want.Valid() {
		return false
	}
	switch p := want.Payload.(type) {
	case *ScalarTypePayload:
		// Stock probe (OB56): string and object accept nil in
		// var-init/assign positions; int/float/bool/int64 do not.
		return want.Class == TypeScalar &&
			(p.Carrier == dialect.BuiltinString || p.Carrier == dialect.BuiltinTypeType ||
				p.Carrier == dialect.BuiltinColor || p.Carrier == dialect.BuiltinObject)
	case *NamedTypePayload:
		switch p.Target.Kind {
		case KindAlias, KindFuncPoint, KindTuple, KindComponent:
			return true
		case KindType:
			d, ok := r.declOf(p.Target).(*ast.DefineTypeDecl)
			return ok && !hasNotNull(d.Decorators)
		}
		return false
	case *FuncTypePayload:
		return want.Class == TypeFunc
	case *ListTypePayload:
		return want.Class == TypeList
	case *MapTypePayload:
		return want.Class == TypeMap
	case *GenericTypePayload:
		// Entity views (bare and <T>) accept nil (V1
		// operandAssignable isEntity branch; Phase 7 stock
		// probe accepted var v entity<LevelObject> = nil).
		return want.Class == TypeGeneric && p.Family == "entity"
	}
	return false
}

// entityViewArg returns the component argument of an
// entity<Comp> handle.
func entityViewArg(h TypeHandle) (TypeHandle, bool) {
	p, ok := h.Payload.(*GenericTypePayload)
	if !ok || h.Class != TypeGeneric || p.Family != "entity" || len(p.Args) != 1 {
		return TypeHandle{}, false
	}
	return p.Args[0], true
}

// isRootEntityView reports the entity<Entity> handle: V1
// rootEntityType's second form. Typed spelling of the text
// rule: an entity view whose single argument is the component
// named Entity (any origin — V1 compared type text).
func isRootEntityView(h TypeHandle) bool {
	arg, ok := entityViewArg(h)
	if !ok {
		return false
	}
	p, ok := arg.Payload.(*NamedTypePayload)
	return ok && p.Target.Kind == KindComponent && p.Target.Name == "Entity"
}

// entityViewAssignable ports V1 entityComponentAssignable
// (bind/replication.go) + the root branch of canAssign
// (bind/binding_types.go): want entity<Base> accepts actual
// entity<Comp> when Comp combines Base, transitively, over
// [combine …] decorators collected from every split part of
// Comp in every origin (V1 BS.ComponentBases accumulation).
func (r *Registry) entityViewAssignable(want, actual TypeHandle) bool {
	if !isEntityGeneric(want) || !isEntityGeneric(actual) {
		return false
	}
	if isRootEntityView(want) {
		return true
	}
	wantArg, wok := entityViewArg(want)
	actualArg, aok := entityViewArg(actual)
	if !wok || !aok {
		return false
	}
	wp, ok1 := wantArg.Payload.(*NamedTypePayload)
	ap, ok2 := actualArg.Payload.(*NamedTypePayload)
	if !ok1 || !ok2 || wp.Target.Kind != KindComponent || ap.Target.Kind != KindComponent {
		return false
	}
	seen := map[SymbolID]bool{}
	var extends func(cur TypeHandle) bool
	extends = func(cur TypeHandle) bool {
		p := cur.Payload.(*NamedTypePayload)
		if seen[p.Target] {
			return false
		}
		seen[p.Target] = true
		if SameType(cur, wantArg) {
			return true
		}
		// Cross-tier identity (SameComponent, components.go).
		if wp2, ok := wantArg.Payload.(*NamedTypePayload); ok && SameComponent(p.Target, wp2.Target) {
			return true
		}
		for _, base := range r.ComponentBases(p.Target.Name) {
			if extends(base) {
				return true
			}
		}
		return false
	}
	return extends(actualArg)
}

// isBareEntity reports the empty entity generic handle.
func isBareEntity(h TypeHandle) bool {
	p, ok := h.Payload.(*GenericTypePayload)
	return ok && h.Class == TypeGeneric && p.Family == "entity" && len(p.Args) == 0
}

// isEntityGeneric reports any entity generic handle, bare or
// with one argument.
func isEntityGeneric(h TypeHandle) bool {
	p, ok := h.Payload.(*GenericTypePayload)
	return ok && h.Class == TypeGeneric && p.Family == "entity" && len(p.Args) <= 1
}

func hasNotNull(decs []ast.Decorator) bool {
	for _, d := range decs {
		if d.Kind == ast.DecoratorCustom && d.Name == "notnull" {
			return true
		}
	}
	return false
}
