package sema

import (
	"slices"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Compound assignment typing: the single owner for verdicts
// of `target op= value` across every writable site (local,
// member, graph field, indexed element). This file answers
// one question — "is this compound update legal, and if not,
// which failure kind produced the diagnostic?" — and returns
// a structured verdict; the checker only renders it (message
// + span). Decisions are ordered rows (first deciding row
// wins), each row carrying its Rule ID, rationale, and stock
// probe source; carrier/operator comparisons live here by
// design (archguard single-owner ratchet).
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
// after this unification) pin every row; the executable
// specification is testdata/corpus_v1/sema-compound.

// CompoundSite distinguishes the writable shapes whose
// compound verdicts differ in a few pinned rows. The rows
// name the sites they apply to; unlisted sites fall through.
type CompoundSite int

const (
	// SiteValue: locals, members, component fields and
	// non-editor graph fields.
	SiteValue CompoundSite = iota
	// SiteIndexed: collection elements (target is the
	// element type, key checked against the key type).
	SiteIndexed
	// SiteEditorExternal: editor-owned graph fields, which
	// reject every write before typing.
	SiteEditorExternal
)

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

// CompoundInput is the typed question put to TypeCompound.
type CompoundInput struct {
	Op         ast.BinaryOp
	Site       CompoundSite
	Target     CastValue  // target read value (element value for indexed)
	TargetType TypeHandle // declared/want type of the target (element type for indexed)
	Value      CastValue  // incoming right-hand value
	Base       TypeHandle // indexed only: base collection type
	Key        CastValue  // indexed only: index key value
}

// CompoundVerdict is the answer: acceptance, the computed
// result type when the operation types, and the failure kind
// plus operand category when it does not.
type CompoundVerdict struct {
	OK       bool
	Fail     CompoundFail
	Result   TypeHandle // operation result type (int for bitwise folds)
	Category string     // operator-invalid category (FailOperatorInvalid only)
	Rule     string     // deciding row ID (provenance for tests/debug)
}

// compoundCtx is the row input: the registry plus the
// compound question.
type compoundCtx struct {
	reg *Registry
	in  CompoundInput
}

// compoundRows is the ordered compound decision table.
// First deciding row wins; a row that does not apply returns
// decided=false and typing continues. The final row always
// decides (operator-invalid), so TypeCompound never falls
// through undecided for a usable target/value pair.
var compoundRows = []contract.Row[compoundCtx, CompoundVerdict]{
	{
		Rule: contract.Rule{
			ID:     "compound-external-target",
			Why:    "editor/external graph fields reject every write before typing",
			Source: "GraphFieldCompat external arm; stock editor-field probes 2026-12-30",
		},
		Try: func(c compoundCtx) (CompoundVerdict, bool) {
			if c.in.Site == SiteEditorExternal {
				return CompoundVerdict{Fail: FailExternalTarget}, true
			}
			return CompoundVerdict{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "compound-index-key-not-fit",
			Why:    "indexed updates first check the key against the collection key type; a mismatch was already diagnosed at the bracket, so the assignment check stays silent",
			Source: "stock probes 2026-12-31: List<int> keyed by string/bool/float/nil all report AssignmentTypeNotMatch at the bracket in read, plain and compound contexts",
		},
		Try: func(c compoundCtx) (CompoundVerdict, bool) {
			if c.in.Site != SiteIndexed {
				return CompoundVerdict{}, false
			}
			_, keyType, _, ok := c.reg.Decompose(c.in.Base)
			if !ok {
				return CompoundVerdict{}, false
			}
			kv := c.in.Key
			if !kv.Type.Valid() && kv.Form.Kind != FormNil {
				return CompoundVerdict{}, false
			}
			if !c.reg.CompatibleValue(keyType, kv, AssignCompat(false)) {
				return CompoundVerdict{Fail: FailKeyNotFit}, true
			}
			return CompoundVerdict{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "compound-vector-arith-target",
			Why:    "vector-valued targets reject arithmetic compound updates at the operator even where the vector ABI would type the binary expression",
			Source: "stock probes I6P55/I6P56 + batch 4 (local vector +=/−=/*=/vector-arith); site-scoped to value targets pending an indexed-vector stock probe",
		},
		Try: func(c compoundCtx) (CompoundVerdict, bool) {
			if c.in.Site != SiteValue || binaryOpFamily[c.in.Op] != famArith {
				return CompoundVerdict{}, false
			}
			if carrier, ok := c.reg.ScalarCarrier(c.in.TargetType); ok && slices.Contains(vectorCarriers, carrier) {
				return CompoundVerdict{Fail: FailOperatorInvalid, Category: "arithmetic"}, true
			}
			return CompoundVerdict{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "compound-binary-result",
			Why:    "when the compound-mode binary operation types, its result must fit the target type again; the fit failure is a result mismatch, not an operator error",
			Source: "stock probes batch 3/4 (float+=1.5-literal, Number+=float promotion, int+=int64-literal accept via promotion ranks)",
		},
		Try: func(c compoundCtx) (CompoundVerdict, bool) {
			res, ok := c.reg.BinaryResultMode(c.in.Op, c.in.Target, c.in.Value, true)
			if !ok {
				return CompoundVerdict{}, false
			}
			if c.in.TargetType.Valid() && !c.reg.CompatibleValue(c.in.TargetType, RuntimeValue(res), AssignCompat(false)) {
				return CompoundVerdict{Fail: FailResultNotFit, Result: res}, true
			}
			return CompoundVerdict{OK: true, Result: res}, true
		},
	},
	{
		Rule: contract.Rule{
			ID:     "compound-bitwise-fold",
			Why:    "bitwise/shift failures on value targets fold into a synthetic int result mismatch instead of an operator error",
			Source: "stock probe I6P50 (int64 &= int) + batch 4 bitwise/shift cells",
		},
		Try: func(c compoundCtx) (CompoundVerdict, bool) {
			cat := binaryInvalidCategory(c.in.Op, classifyOpnd(c.reg, c.in.Target), classifyOpnd(c.reg, c.in.Value))
			if c.in.Site == SiteValue && cat == "bitwise" {
				return CompoundVerdict{Fail: FailResultNotFit, Result: ScalarType(dialect.BuiltinInt)}, true
			}
			return CompoundVerdict{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "compound-enum-value-flow",
			Why:    "int-carrier enum values combine into int or same-enum value targets under arithmetic compound assignment (expression-mode enum arithmetic still rejects)",
			Source: "stock probes 2026-12-31: int += enumParam and enum += enumParam accept; enum += int/int-literal rejects as result mismatch",
		},
		Try: func(c compoundCtx) (CompoundVerdict, bool) {
			if c.in.Site == SiteValue && c.reg.compoundEnumAcceptable(c.in.Op, c.in.Value, c.in.TargetType) {
				return CompoundVerdict{OK: true, Result: c.in.TargetType}, true
			}
			return CompoundVerdict{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "compound-bigfloat-mod-fold",
			Why:    "% on a BigFloat value target folds into the assignment check (synthetic int result), unlike expression mode where BigFloat % is NonNumericForArithmetic",
			Source: "stock probes I6P47 + batch 4 (BigFloat %% int/BigFloat)",
		},
		Try: func(c compoundCtx) (CompoundVerdict, bool) {
			if c.in.Site == SiteValue && c.reg.compoundModOnBigFloatTarget(c.in.Op, c.in.TargetType) {
				return CompoundVerdict{Fail: FailResultNotFit, Result: ScalarType(dialect.BuiltinInt)}, true
			}
			return CompoundVerdict{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "compound-indexed-string-operator",
			Why:    "string elements under non-+ indexed compound operators report the operator error instead of folding into the assignment check",
			Source: "stock probe batch 4: List<string> -= string is NonNumericForArithmetic; List<string> += string accepts",
		},
		Try: func(c compoundCtx) (CompoundVerdict, bool) {
			if c.in.Site == SiteIndexed && c.reg.indexedStringElementRejectsOp(c.in.TargetType, c.in.Op) {
				return CompoundVerdict{Fail: FailOperatorInvalid, Category: "arithmetic"}, true
			}
			return CompoundVerdict{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "compound-value-not-fit",
			Why:    "when the incoming value itself does not fit the target — always for indexed elements, only for scalar/enum value targets — stock reports the assignment, not the operator",
			Source: "stock probes batch 4 (int += true/nil/string-param, list element += string/float/nil)",
		},
		Try: func(c compoundCtx) (CompoundVerdict, bool) {
			vv := c.in.Value
			if !c.in.TargetType.Valid() || (!vv.Type.Valid() && vv.Form.Kind != FormNil) {
				return CompoundVerdict{}, false
			}
			scalarOrIndexed := c.in.Site == SiteIndexed || compoundTargetScalarOrEnum(c.in.TargetType)
			if scalarOrIndexed && !c.reg.CompatibleValue(c.in.TargetType, vv, AssignCompat(false)) {
				return CompoundVerdict{Fail: FailValueNotFit}, true
			}
			return CompoundVerdict{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "compound-operator-invalid",
			Why:    "everything else is an operator error in the operand category (arithmetic/bitwise/vector/comparison/logic)",
			Source: "stock probes I6P49 (bool +=) + batch 4 category cells",
		},
		Try: func(c compoundCtx) (CompoundVerdict, bool) {
			cat := binaryInvalidCategory(c.in.Op, classifyOpnd(c.reg, c.in.Target), classifyOpnd(c.reg, c.in.Value))
			return CompoundVerdict{Fail: FailOperatorInvalid, Category: cat}, true
		},
	},
}

// TypeCompound types one compound assignment update and
// returns its structured verdict. It is the single owner for
// compound legality; callers render the verdict.
func (r *Registry) TypeCompound(in CompoundInput) CompoundVerdict {
	v, rule, ok := contract.RunOrdered(compoundCtx{reg: r, in: in}, compoundRows)
	if !ok {
		// Unreachable while the final row decides; kept as a
		// defensive operator-invalid so a future row edit
		// cannot silently accept.
		return CompoundVerdict{Fail: FailOperatorInvalid, Category: "arithmetic"}
	}
	v.Rule = rule.ID
	return v
}

// compoundEnumAcceptable is the enum-flow predicate of the
// compound-enum-value-flow row.
func (r *Registry) compoundEnumAcceptable(op ast.BinaryOp, vv CastValue, targetT TypeHandle) bool {
	if binaryOpFamily[op] != famArith {
		return false
	}
	id, isNamed := namedTarget(vv.Type)
	if !isNamed || id.Kind != KindEnum {
		return false
	}
	carrier, ok := r.ScalarCarrier(vv.Type)
	if !ok || carrier != dialect.BuiltinInt {
		return false
	}
	if tc, ok := scalarCarrierOf(targetT); ok && tc == dialect.BuiltinInt {
		return true
	}
	if tid, isNamed := namedTarget(targetT); isNamed && tid == id {
		return true
	}
	return false
}

// compoundModOnBigFloatTarget is the BigFloat % predicate of
// the compound-bigfloat-mod-fold row.
func (r *Registry) compoundModOnBigFloatTarget(op ast.BinaryOp, targetT TypeHandle) bool {
	if op != ast.OpMod {
		return false
	}
	carrier, ok := r.ScalarCarrier(targetT)
	return ok && carrier == dialect.BuiltinBigFloat
}

// compoundTargetScalarOrEnum reports whether a compound
// target is a scalar or enum type (the value-not-fit row's
// value-target scope).
func compoundTargetScalarOrEnum(t TypeHandle) bool {
	if _, ok := scalarCarrierOf(t); ok {
		return true
	}
	id, isNamed := namedTarget(t)
	return isNamed && id.Kind == KindEnum
}

// indexedStringElementRejectsOp is the string-element
// predicate of the compound-indexed-string-operator row.
func (r *Registry) indexedStringElementRejectsOp(targetT TypeHandle, op ast.BinaryOp) bool {
	carrier, ok := r.ScalarCarrier(targetT)
	return ok && carrier == dialect.BuiltinString && op != ast.OpAdd
}
