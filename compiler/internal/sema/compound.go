package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Compound assignment typing: the single owner for verdicts
// of `target op= value` across every writable site (local,
// member, graph field, indexed element). This file answers
// one question — "is this compound update legal, and if not,
// which failure kind produced the diagnostic?" — and returns
// a structured verdict; the checker only renders it (message
// + span). The decision is a named sequential algorithm
// (see TypeCompound), not a row table: each step below is a
// stock-pinned rule whose order is the semantics.
// Carrier/operator comparisons live here by design
// (archguard single-owner ratchet).
//
// Verdict vocabulary (CompoundFail):
//   - FailKeyNotFit: indexed key does not fit the key type.
//     The index check already emitted the bracket-anchored
//     diagnostic; the assignment check stays silent.
//   - FailValueNotFit: the incoming value itself does not
//     fit the target type (checker renders it against the
//     value type name).
//   - FailResultNotFit: the operation types, but its result
//     does not fit the target (checker renders the result
//     type from the verdict).
//   - FailOperatorInvalid: the operation is not defined for
//     these operands (checker renders the category).
//   - FailExternalTarget: editor/external graph field;
//     every write rejects before typing.
//
// Stock probes 2026-12-31 (batch 4, 230 cases, all matching
// after this unification) pin every step; the executable
// specification is testdata/corpus_v1/sema-compound.

// Place is the resolved lvalue a compound update writes
// through: locals, members, component/graph fields, and
// indexed elements all reduce to this one shape. Type is
// the declared type (the element type for indexed places);
// Read is the current-value operand the compound binary
// types against (the element value for indexed places);
// Index is set only for indexed places; External marks
// editor-owned graph fields, which reject every write.
type Place struct {
	Type     TypeHandle
	Read     CastValue
	Index    *IndexPlace
	External bool
	Readonly bool
}

// IndexPlace is the indexed part of a Place: the base
// collection type and the already-checked key value.
type IndexPlace struct {
	Base TypeHandle
	Key  CastValue
}

// Indexed reports whether the place writes through an index.
func (p Place) Indexed() bool { return p.Index != nil }

// CompoundFail is the structured reason a compound update
// was rejected (FailNone when accepted).
type CompoundFail int

const (
	FailNone CompoundFail = iota
	FailKeyNotFit
	FailValueNotFit
	FailResultNotFit
	FailOperatorInvalid
	FailExternalTarget
)

// CompoundVerdict is the answer: acceptance, the computed
// result type when the operation types, and the failure kind
// plus typed operator category when it does not.
type CompoundVerdict struct {
	OK       bool
	Fail     CompoundFail
	Result   TypeHandle   // operation result type (int for bitwise folds)
	Category OperatorFail // operator-invalid category (FailOperatorInvalid only)
}

// typeCompound types one compound assignment update against
// place and returns its structured verdict. It is the
// single owner for compound legality; callers render the
// verdict. Steps run in stock order — reordering them
// changes which failure a given update reports.
func (r *Registry) typeCompound(place Place, op ast.BinaryOp, value CastValue) CompoundVerdict {
	// External editor fields reject every write before typing.
	if place.External {
		return CompoundVerdict{Fail: FailExternalTarget}
	}
	indexed := place.Indexed()
	// Indexed keys were already diagnosed at the bracket by
	// the index check; a key mismatch stays silent here.
	if indexed && r.indexVerdictOf(place.Index.Base, place.Index.Key).Fail == IndexKeyNotFit {
		return CompoundVerdict{Fail: FailKeyNotFit}
	}
	// Vector-valued value targets reject arithmetic compound
	// updates at the operator even where the vector ABI
	// would type the binary expression (stock probes
	// I6P55/I6P56 + batch 4; value targets only, pending an
	// indexed-vector stock probe).
	if !indexed && binaryOpFamily[op] == famArith && r.FactsOf(place.Type).IsVector {
		return CompoundVerdict{Fail: FailOperatorInvalid, Category: FailArith}
	}
	// The compound-mode binary types against the read value;
	// when it types, its result must fit the target again.
	bv := r.binaryType(op, place.Read, value, true)
	if bv.OK {
		if place.Type.Valid() && !r.compatibleValue(place.Type, RuntimeValue(bv.Result), AssignCompat(false)) {
			return CompoundVerdict{Fail: FailResultNotFit, Result: bv.Result}
		}
		return CompoundVerdict{OK: true, Result: bv.Result}
	}
	// From here the binary did not type. Bitwise/shift
	// failures on value targets fold into a synthetic int
	// result mismatch (stock probe I6P50 + batch 4).
	if !indexed && bv.Fail == FailBitwise {
		return CompoundVerdict{Fail: FailResultNotFit, Result: ScalarType(dialect.BuiltinInt)}
	}
	// Int-carrier enum values combine into int or same-enum
	// value targets (stock probes 2026-12-31).
	if !indexed && r.compoundEnumAcceptable(op, value, place.Type) {
		return CompoundVerdict{OK: true, Result: place.Type}
	}
	// % on a BigFloat value target folds into the assignment
	// check (stock probes I6P47 + batch 4).
	if !indexed && r.compoundModOnBigFloatTarget(op, place.Type) {
		return CompoundVerdict{Fail: FailResultNotFit, Result: ScalarType(dialect.BuiltinInt)}
	}
	// String elements under non-+ indexed operators report
	// the operator error instead of folding (batch 4).
	if indexed && r.indexedStringElementRejectsOp(place.Type, op) {
		return CompoundVerdict{Fail: FailOperatorInvalid, Category: FailArith}
	}
	// When the incoming value itself does not fit the
	// target — always for indexed elements, only for
	// scalar/enum value targets — stock reports the
	// assignment, not the operator (batch 4).
	if place.Type.Valid() && (value.Type.Valid() || value.Form.Kind == FormNil) &&
		(indexed || r.FactsOf(place.Type).ScalarOrEnum) &&
		!r.compatibleValue(place.Type, value, AssignCompat(false)) {
		return CompoundVerdict{Fail: FailValueNotFit}
	}
	return CompoundVerdict{Fail: FailOperatorInvalid, Category: bv.Fail}
}

// compoundEnumAcceptable is the enum-flow predicate of the
// typeCompound enum step.
func (r *Registry) compoundEnumAcceptable(op ast.BinaryOp, vv CastValue, targetT TypeHandle) bool {
	if binaryOpFamily[op] != famArith {
		return false
	}
	vf := r.FactsOf(vv.Type)
	if !vf.IsEnum || !vf.CarrierOK || vf.Carrier != dialect.BuiltinInt {
		return false
	}
	tf := r.FactsOf(targetT)
	if tf.ExactOK && tf.ExactCarrier == dialect.BuiltinInt {
		return true
	}
	return tf.NamedOK && tf.Named == vf.Named
}

// compoundModOnBigFloatTarget is the BigFloat % predicate of
// the TypeCompound BigFloat-mod step.
func (r *Registry) compoundModOnBigFloatTarget(op ast.BinaryOp, targetT TypeHandle) bool {
	if op != ast.OpMod {
		return false
	}
	f := r.FactsOf(targetT)
	return f.CarrierOK && f.Carrier == dialect.BuiltinBigFloat
}

// indexedStringElementRejectsOp is the string-element
// predicate of the TypeCompound indexed-string step.
func (r *Registry) indexedStringElementRejectsOp(targetT TypeHandle, op ast.BinaryOp) bool {
	f := r.FactsOf(targetT)
	return f.CarrierOK && f.Carrier == dialect.BuiltinString && op != ast.OpAdd
}
