package emit

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

// Operator emission lands in 4.4; these stubs keep the value
// dispatcher total until then.
func (b *builder) emitUnary(fc *fnCtx, span contract.Span, op ir.UnaryOp, v *ir.Expr) *wire.Msg {
	b.unsupported(span, "unary emit lands in 4.4")
	return wire.NewMsg(wire.MsgVarValue)
}

func (b *builder) emitBinary(fc *fnCtx, e *ir.Expr) *wire.Msg {
	b.unsupported(e.Span, "binary emit lands in 4.4")
	return wire.NewMsg(wire.MsgVarValue)
}

var _ = dialect.BuiltinInt
