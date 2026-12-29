package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
)

// Literal-cast match table (Phase 8R Increment 5). Sema
// decides whether a literal cast accepts and whether the
// literal reads its target's zero slot (this table, body of the
// cast-literal outer rule in cast.go); emit encodes the verdict
// (emit/carrier_behavior.go). Rows keep the pre-Inc5
// ruleCastLiteral verdicts; same-carrier pairs never reach here
// (cast-declared above accepts first; probes S009/I5P15 keep
// the value), so the cross row names only truly-cross pairs.
// Truth: stock probes I5P1–I5P15 + S009_cast (census Inc5);
// BigFloat-cast panic and string->object divergence recorded
// there, unchanged here.

type litCastCtx struct {
	reg    *Registry
	target TypeHandle
	value  CastValue
}

// pair returns the scalar carriers of the literal value type and
// the cast target. The old if-chain required both to resolve
// before the keep/zero rows could fire; the fallback row makes
// its own carrier query.
func (c litCastCtx) pair() (vc, tc dialect.BuiltinType, vok, tok bool) {
	vc, vok = scalarCarrierOf(c.value.Type)
	tc, tok = scalarCarrierOf(c.target)
	return vc, tc, vok, tok
}

// litCastRows is the ordered literal-cast decision table. First
// matching row wins.
var litCastRows = []contract.Row[litCastCtx, CastResult]{
	{
		Rule: contract.Rule{
			ID:     "cast-lit-int-int64-keep",
			Why:    "int constant keeps its value into int64 when the frontend parse is representable (base-0 semantics)",
			Source: "bind/binding_types.go bindLiteralCast; stock probes I4P15/I5P8",
		},
		Try: func(c litCastCtx) (CastResult, bool) {
			vc, tc, vok, tok := c.pair()
			_, i64ok := c.value.Form.Literal.Int64()
			if vok && tok && vc == dialect.BuiltinInt && tc == dialect.BuiltinInt64 && i64ok {
				return accept(CastResult{})
			}
			return CastResult{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "cast-lit-cross-zero",
			Why:    "cross-scalar numeric constant casts (int->float, float->int) read the target zero slot; same-carrier pairs are accepted earlier by cast-declared and keep their value",
			Source: "bind/binding_types.go bindLiteralCast; stock probes I5P1/I5P7",
		},
		Try: func(c litCastCtx) (CastResult, bool) {
			vc, tc, vok, tok := c.pair()
			if vok && tok && ((vc == dialect.BuiltinInt && tc == dialect.BuiltinFloat) ||
				(vc == dialect.BuiltinFloat && tc == dialect.BuiltinInt)) {
				return accept(CastResult{LiteralZero: tc, HasLiteralZero: true})
			}
			return CastResult{}, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "cast-lit-carrier-zero",
			Why:    "any other literal reads the target carrier's zero slot when the target has a scalar carrier chain",
			Source: "bind/binding_types.go bindLiteralCast (V1 E-021); stock probes I5P3/I5P6/I5P9/I5P12-I5P14",
		},
		Try: func(c litCastCtx) (CastResult, bool) {
			if carrier, ok := c.reg.ScalarCarrier(c.target); ok {
				return accept(CastResult{LiteralZero: carrier, HasLiteralZero: true})
			}
			return CastResult{}, false
		},
	},
}

// ruleCastLiteral is the cast-literal outer rule body: it only
// gates on the value form and runs the ordered litCastRows.
func ruleCastLiteral(r *Registry, target TypeHandle, value CastValue) (CastResult, bool) {
	if value.Form.Kind != FormLiteral {
		return CastResult{}, false
	}
	res, _, ok := contract.RunOrdered(litCastCtx{reg: r, target: target, value: value}, litCastRows)
	return res, ok
}
