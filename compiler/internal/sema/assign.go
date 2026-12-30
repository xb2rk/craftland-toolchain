package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// isKnownType reports whether h carries a resolved type that
// can hold a default value (V1 isKnownType). With handles,
// construction is the resolution: a valid handle is known by
// construction (scalar carriers, named decls, collections,
// entity generics, alias and funcpoint names all resolve
// through ResolveType or fail to invalid).
func isKnownType(h TypeHandle) bool { return h.Valid() }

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

// nilCastDefault returns the scalar carrier whose zero value
// (nil as T) produces (V1 nilCastDefault). Reference-like
// types report false; the caller emits nil.
func (r *Registry) nilCastDefault(h TypeHandle) (dialect.BuiltinType, bool) {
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
// NOTE (probe 2026-12-30): valued returns are not type-checked
// against the result at all in stock, so checkReturn no longer
// consults this context; the compat-core cell remains pinned
// by cast tests as the [accept T] decision semantics.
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
		if !compoundWantOK(ctx.Op, want) {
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
			if mp, ok := want.Payload.(*MapTypePayload); ok && want.Class == TypeMap && isObjectScalar(mp.Key) && isObjectScalar(mp.Elem) {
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
		// [accept T] builtin enums/defines accept T values
		// in return position only (stock probe 2026-12-30).
		if r.acceptsValue(want, arg) {
			return true
		}
		// Stock return compatibility does not compare
		// func-point signatures at all (probe 2026-12-30:
		// param- and result-mismatched func values return
		// cleanly, including plain local reads); every
		// other write position checks the signature.
		if _, ok := r.funcSignatureOf(want); ok {
			if _, ok := r.funcSignatureOf(arg.Type); ok {
				return true
			}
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
