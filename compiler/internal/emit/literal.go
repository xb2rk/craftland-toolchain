package emit

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

const (
	minInt32 = -2147483648
	maxInt32 = 2147483647
)

// encodeLiteral is the single typed-value → VarValue path.
// The literal was parsed exactly once by the frontend
// (Phase 8R Increment 4); the target carrier (from the checked
// type at the site) drives boxing/encoding only. Spelling is
// used solely for diagnostic text.
func (b *builder) encodeLiteral(lit *ir.LiteralPayload, target ir.TypeRef, span contract.Span) *wire.Msg {
	carrier := carrierOf(target)
	v := lit.Value
	switch v.Kind {
	case dialect.LitInt:
		if carrier == dialect.BuiltinBigFloat {
			if v.DecOK {
				return wire.VarValueBigFloat(v.Dec)
			}
			b.unsupported(span, "unsupported BigFloat literal %q", lit.Text)
			return wire.VarValueInt(0)
		}
		if !v.I64OK {
			b.unsupported(span, "unsupported int literal %q", lit.Text)
			return wire.VarValueInt(0)
		}
		n := v.I64
		if carrier == dialect.BuiltinInt64 || n < minInt32 || n > maxInt32 {
			return wire.VarValueInt64(uint64(n))
		}
		return wire.VarValueInt(n)
	case dialect.LitFloat, dialect.LitImag:
		if carrier == dialect.BuiltinBigFloat {
			if v.DecOK {
				return wire.VarValueBigFloat(v.Dec)
			}
			b.unsupported(span, "unsupported BigFloat literal %q", lit.Text)
			return wire.VarValueInt(0)
		}
		if !v.F64OK {
			b.unsupported(span, "unsupported float literal %q", lit.Text)
			return wire.VarValueFloat(0)
		}
		return wire.VarValueFloat(v.F64)
	case dialect.LitString:
		return wire.VarValueString(v.Str)
	case dialect.LitBool:
		return wire.VarValueBool(v.Bool)
	case dialect.LitNil:
		return wire.NewMsg(wire.MsgVarValue)
	case dialect.LitRune:
		return wire.VarValueInt(int64(v.Rune))
	case dialect.LitColor:
		if v.ColorOK {
			return wire.VarValueInt(v.Color)
		}
		b.unsupported(span, "unsupported color literal %q", lit.Text)
		return wire.VarValueInt(0)
	default:
		b.unsupported(span, "unsupported literal kind %d", v.Kind)
		return wire.VarValueInt(0)
	}
}

// zeroValue builds the zero VarValue for a type from its
// carrier's ZeroKind fact (dialect owns the fact, wire owns
// the encoding). Non-carrier types zero to the empty VarValue.
func (b *builder) zeroValue(t ir.TypeRef) *wire.Msg {
	carrier := carrierOf(t)
	row, ok := dialect.CarrierOf(carrier)
	if !ok {
		return wire.NewMsg(wire.MsgVarValue)
	}
	switch row.ZeroKind {
	case dialect.ZeroBool:
		return wire.VarValueBool(false)
	case dialect.ZeroInt:
		return wire.VarValueInt(0)
	case dialect.ZeroBoxedInt64:
		return wire.BoxedInt64Value(0)
	case dialect.ZeroFloat:
		return wire.VarValueFloat(0)
	case dialect.ZeroString:
		return wire.VarValueString("")
	case dialect.ZeroVector2:
		return wire.VarValueVector2(0, 0)
	case dialect.ZeroVector3:
		return wire.VarValueVector3(0, 0, 0)
	case dialect.ZeroQuaternion:
		return wire.VarValueQuaternion([]float64{0, 0, 0, 0})
	case dialect.ZeroBigFloat:
		return wire.VarValueBigFloat(dialect.Decimal{Digits: "0"})
	default:
		// ZeroNone rows carry no ZeroLiteral in the dialect
		// table (verified at carrier init); there is no
		// text zero to encode.
		return wire.NewMsg(wire.MsgVarValue)
	}
}
