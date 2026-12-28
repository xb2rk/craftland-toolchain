package emit

import (
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

// emitValueExpr encodes one operand expression. Kinds land
// incrementally (4.3/4.4); unhandled kinds diagnose.
func (b *builder) emitValueExpr(fc *fnCtx, e *ir.Expr) *wire.Msg {
	if e == nil {
		return wire.NewMsg(wire.MsgVarValue)
	}
	if e.Kind == ir.ExprLiteral {
		if lit, ok := e.Payload.(*ir.LiteralPayload); ok {
			return b.encodeLiteral(lit, e.Type, e.Span)
		}
	}
	b.unsupported(e.Span, "expression kind %v emit lands in 4.3", e.Kind)
	return wire.NewMsg(wire.MsgVarValue)
}
