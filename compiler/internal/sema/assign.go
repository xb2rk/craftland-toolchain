package sema

import (
	"craftland/compiler/internal/dialect"
)

// LoopIndexType reports whether h may bound a counted loop:
// int, float, and Number only — int64 and BigFloat are
// rejected by stock.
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

// typeFits is the type-to-type core of
// assignmentCompatibleAtMode (bind/source_types.go), reached
// only through CompatibleValue:
//
// - strict identity (SameType);
// - alias expansion on the want side (aliasAccepts,
// any/all over the alias expression tree);
// - function signature equivalence for funcpoint/inline
// mixes;
// - the strict ID-pair conversions by dialect pin
// (BigFloat 69 accepts int/int64/float outside containers,
// float and int64 accept int, int accepts Type,
// ScriptID accepts StaticScriptID);
// - string accepts any valid actual;
// - enum values flow to their storage carrier (
// enumScalar branch) and to their [element] type;
// - nominal inheritance through define parents (
// nominalAssignable);
// - entity-view relations (root entity, [combine] bases);
// - collection element assignability, recursed with
// inContainer=true so the BigFloat pair is blocked inside
// List/Map.
func (r *Registry) typeFits(want, actual TypeHandle, inContainer bool) bool {
	return r.assignable(want, actual, inContainer, false, map[SymbolID]bool{})
}

// CompatKind selects the write-site context for value
// compatibility (Pattern F: one matrix, parameterized).
type CompatKind uint8

const (
	CompatAssign     CompatKind = iota // plain assign/init/tuple-field
	CompatCallArg                      // call argument
	CompatGraphField                   // plain graph-field write (compound goes through TypeCompound)
)

// CompatCtx parameterizes value compatibility by write context.
type CompatCtx struct {
	Kind        CompatKind
	InContainer bool
	Builtin     bool // call: builtin erased-collection rules
	External    bool // graph field external target
}

// AssignCompat is the plain write context: assignment,
// initializer, tuple field, collection element.
func AssignCompat(inContainer bool) CompatCtx {
	return CompatCtx{Kind: CompatAssign, InContainer: inContainer}
}

// There is deliberately no return-statement compat context:
// stock does not type-check valued returns against the
// declared result at all (checkReturn only binds the
// expression contextually), so a return-fit matrix would be
// dead semantics. Nil returns bind through checkExprExpected.

// CallCompat is the call-argument context (
// callArgumentAssignable erased-collection rules apply to
// builtin candidates).
func CallCompat(builtin bool) CompatCtx {
	return CompatCtx{Kind: CompatCallArg, Builtin: builtin}
}

// GraphFieldCompat is the plain graph-field write context
// (external editor fields reject all writes). Compound
// graph-field writes are typed by TypeCompound
// (compound.go), the single owner for compound verdicts;
// this context only answers plain fit.
func GraphFieldCompat(external bool) CompatCtx {
	return CompatCtx{Kind: CompatGraphField, External: external}
}

// literalOutsideInt32Range reports an integer literal in
// int64 form written to an int-carrier target outside the
// int32 range: the int carrier is 32-bit in stock, so the
// write mismatches at the target (probes I4P6, 2026-12-31
// int-range probes) even though the literal itself parses.
// Int64/BigFloat/Number targets are unaffected.
func literalOutsideInt32Range(want TypeHandle, arg CastValue, r *Registry) bool {
	if arg.Form.Kind != FormLiteral || arg.Form.Literal.Kind != dialect.LitInt {
		return false
	}
	n, ok := arg.Form.Literal.Int64()
	if !ok || (n >= -2147483648 && n <= 2147483647) {
		return false
	}
	car, ok := r.ScalarCarrier(want)
	return ok && car == dialect.BuiltinInt
}

// compatibleValue reports whether arg may be written to want
// under ctx. Single owner for write-site compatibility (F).
// Plain assigns and plain graph-field writes share one
// prefix (nil → constructor fit → type fit); graph fields
// add only the external-editor guard. Call arguments keep
// their own branch: erased-collection and func-signature
// rules have no plain-write equivalent.
func (r *Registry) compatibleValue(want TypeHandle, arg CastValue, ctx CompatCtx) bool {
	if ctx.Kind == CompatGraphField && ctx.External {
		return false
	}
	// Broken handles (shadow defines, enums with
	// unresolvable [element]) fit permissively in both
	// directions: stock reports only the declaration-side
	// diagnostics, never use-site mismatches against them
	// (probes 2026-12-31).
	if r.isBrokenHandle(want) ||
		(arg.Type.Valid() && r.isBrokenHandle(arg.Type)) {
		return true
	}
	if literalOutsideInt32Range(want, arg, r) {
		return false
	}
	switch ctx.Kind {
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
		if arg.Form.Kind == FormNil && r.nilAssignable(want) {
			return true
		}
		if wf, ok := r.funcSignatureOf(want); ok {
			if arg.Form.Kind == FormNil {
				return true
			}
			if af, ok := r.funcSignatureOf(arg.Type); ok {
				return r.sameFuncSignatureForFit(wf, af)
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
	default: // CompatAssign + plain CompatGraphField (external handled above)
		if arg.Form.Kind == FormNil {
			return r.nilAssignable(want)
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
