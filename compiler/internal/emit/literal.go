package emit

import (
	"strconv"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

const (
	minInt32 = -2147483648
	maxInt32 = 2147483647
)

// encodeLiteral is the single literal-text → VarValue path.
// The target carrier (from the checked type at the site)
// drives boxing/encoding; all parsing goes through strconv
// after underscore stripping.
func (b *builder) encodeLiteral(lit *ir.LiteralPayload, target ir.TypeRef, span contract.Span) *wire.Msg {
	carrier := carrierOf(target)
	text := lit.Text
	if lit.Neg && !strings.HasPrefix(text, "-") {
		text = "-" + text
	}
	switch lit.Kind {
	case ir.LitInt:
		if carrier == dialect.BuiltinBigFloat {
			if v, ok := wire.VarValueBigFloat(text); ok {
				return v
			}
			b.unsupported(span, "unsupported BigFloat literal %q (mantissa overflow)", text)
			return wire.VarValueInt(0)
		}
		n, ok := parseIntLiteral(text)
		if !ok {
			b.unsupported(span, "unsupported int literal %q", text)
			return wire.VarValueInt(0)
		}
		if carrier == dialect.BuiltinInt64 || n < minInt32 || n > maxInt32 {
			return wire.VarValueInt64(uint64(n))
		}
		return wire.VarValueInt(n)
	case ir.LitFloat, ir.LitImag:
		if carrier == dialect.BuiltinBigFloat {
			if v, ok := wire.VarValueBigFloat(text); ok {
				return v
			}
			b.unsupported(span, "unsupported BigFloat literal %q", text)
			return wire.VarValueInt(0)
		}
		f, ok := parseFloatLiteral(text)
		if !ok {
			b.unsupported(span, "unsupported float literal %q", text)
			return wire.VarValueFloat(0)
		}
		return wire.VarValueFloat(f)
	case ir.LitString:
		return wire.VarValueString(unquoteString(lit.Text))
	case ir.LitBool:
		return wire.VarValueBool(lit.Text == "true")
	case ir.LitNil:
		return wire.NewMsg(wire.MsgVarValue)
	case ir.LitRune:
		return wire.VarValueInt(int64(decodeRuneLiteral(lit.Text)))
	case ir.LitColor:
		if v, ok := parseColorLiteral(lit.Text); ok {
			return wire.VarValueInt(v)
		}
		b.unsupported(span, "unsupported color literal %q", lit.Text)
		return wire.VarValueInt(0)
	default:
		b.unsupported(span, "unsupported literal kind %d", lit.Kind)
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
		if v, ok := wire.VarValueBigFloat("0"); ok {
			return v
		}
		return wire.NewMsg(wire.MsgVarValue)
	default:
		if row.ZeroLiteral != "" {
			return b.encodeLiteral(&ir.LiteralPayload{Kind: literalKindOf(row.PrimitiveLiteral), Text: row.ZeroLiteral}, t, contract.Span{})
		}
		return wire.NewMsg(wire.MsgVarValue)
	}
}

func literalKindOf(class dialect.LiteralClass) ir.LiteralKind {
	switch class {
	case dialect.LiteralBool:
		return ir.LitBool
	case dialect.LiteralString:
		return ir.LitString
	case dialect.LiteralInt:
		return ir.LitInt
	case dialect.LiteralFloat:
		return ir.LitFloat
	case dialect.LiteralColor:
		return ir.LitColor
	}
	return ir.LitInt
}

func parseIntLiteral(s string) (int64, bool) {
	s = strings.ReplaceAll(s, "_", "")
	n, err := strconv.ParseInt(s, 0, 64)
	return n, err == nil
}

func parseFloatLiteral(s string) (float64, bool) {
	s = strings.ReplaceAll(s, "_", "")
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

func unquoteString(s string) string {
	if len(s) >= 2 && s[0] == '`' && s[len(s)-1] == '`' {
		return s[1 : len(s)-1]
	}
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func decodeRuneLiteral(s string) rune {
	inner := strings.Trim(s, "'")
	if u, err := strconv.Unquote(`'` + inner + `'`); err == nil {
		for _, r := range u {
			return r
		}
	}
	for _, r := range inner {
		return r
	}
	return 0
}

func parseColorLiteral(text string) (int64, bool) {
	hex, ok := strings.CutPrefix(text, "#")
	if !ok {
		return 0, false
	}
	switch len(hex) {
	case 3:
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]}) + "ff"
	case 4:
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2], hex[3], hex[3]})
	case 6:
		hex += "ff"
	case 8:
	default:
		return 0, false
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return 0, false
	}
	return int64(int32(v)), true
}
