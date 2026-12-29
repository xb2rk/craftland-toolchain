package emit

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

// encodeLiteral is the single typed-value → VarValue path.
// The literal was parsed exactly once by the frontend
// (Phase 8R Increment 4); the target carrier (from the checked
// type at the site) selects an encode-plan row in
// carrier_behavior.go and nothing else — no carrier branching
// lives here. Spelling is used solely for diagnostic text.
func (b *builder) encodeLiteral(lit *ir.LiteralPayload, target ir.TypeRef, span contract.Span) *wire.Msg {
	carrier := carrierOf(target)
	if fn, ok := encodeSpecialTable[encodeKey{kind: lit.Value.Kind, target: carrier}]; ok {
		return fn(b, lit, target, span)
	}
	if fn, ok := encodeDefaultTable[lit.Value.Kind]; ok {
		return fn(b, lit, target, span)
	}
	b.unsupported(span, "unsupported literal kind %d", lit.Value.Kind)
	return wire.VarValueInt(0)
}

// zeroValue builds the zero VarValue for a type from its
// carrier's ZeroKind fact via the zeroWireByKind table
// (dialect owns the fact, emit owns the wire constructor,
// carrier_behavior.go owns the row). Non-carrier types and
// ZeroNone rows zero to the empty VarValue.
func (b *builder) zeroValue(t ir.TypeRef) *wire.Msg {
	row, ok := dialect.CarrierOf(carrierOf(t))
	if !ok {
		return wire.NewMsg(wire.MsgVarValue)
	}
	if mk, ok := zeroWireByKind[row.ZeroKind]; ok {
		return mk()
	}
	return wire.NewMsg(wire.MsgVarValue)
}
