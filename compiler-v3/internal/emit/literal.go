package emit

import (
	"strconv"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/wire"
)

const (
	minInt32 = -2147483648
	maxInt32 = 2147483647
)

// encodeLiteral is the single literal-text → VarValue path. The
// target carrier (from sema's resolved type) drives boxing/encoding
// (V1 bindExpectedType retyping). All parsing goes through strconv
// after underscore stripping (closes the v2.5 hand-parser gaps:
// hex/exponent/escape forms).
func (b *builder) encodeLiteral(lit *ir.LiteralPayload, target ir.TypeRef, span contract.Span) *wire.Msg {
	carrier := carrierOf(target)
	switch lit.Kind {
	case ast.LitInt:
		if carrier == dialect.BuiltinBigFloat {
			if v, ok := wire.VarValueBigFloat(decimalText(lit)); ok {
				return v
			}
			// Mantissa beyond uint64: V1 bigFloatLiteralValue also
			// fails here (honest unsupported, known-diff candidate).
			b.unsupported(span, "unsupported BigFloat literal %q (mantissa overflow)", lit.Text)
			return wire.VarValueInt(0)
		}
		n, ok := parseIntLiteral(lit.Text, lit.Neg)
		if !ok {
			b.unsupported(span, "unsupported int literal %q", lit.Text)
			return wire.VarValueInt(0)
		}
		if dialect.CarrierOf(carrier).Boxed || n < minInt32 || n > maxInt32 {
			return wire.VarValueInt64(uint64(n))
		}
		return wire.VarValueInt(n)
	case ast.LitFloat:
		if carrier == dialect.BuiltinBigFloat {
			if v, ok := wire.VarValueBigFloat(decimalText(lit)); ok {
				return v
			}
		}
		f, ok := parseFloatLiteral(lit.Text, lit.Neg)
		if !ok {
			b.unsupported(span, "unsupported float literal %q", lit.Text)
			return wire.VarValueFloat(0)
		}
		return wire.VarValueFloat(f)
	case ast.LitString:
		return wire.VarValueString(unquoteString(lit.Text))
	case ast.LitBool:
		return wire.VarValueBool(lit.Text == "true")
	case ast.LitNil:
		return wire.NewMsg(map[int][]any{})
	case ast.LitRune:
		return wire.VarValueInt(int64(decodeRuneLiteral(lit.Text)))
	case ast.LitColor:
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

// zeroScalar is the zero VarValue for a carrier (spec-driven).
func zeroScalar(c dialect.BuiltinType) *wire.Msg {
	switch {
	case c == dialect.BuiltinBool:
		return wire.VarValueBool(false)
	case c == dialect.BuiltinInt || c == dialect.BuiltinInt64 || c == dialect.BuiltinColor || c == dialect.BuiltinTypeType:
		return wire.VarValueInt(0)
	case c == dialect.BuiltinFloat:
		return wire.VarValueFloat(0)
	case c == dialect.BuiltinString:
		return wire.VarValueString("")
	case c == dialect.BuiltinBigFloat:
		if v, ok := wire.VarValueBigFloat("0"); ok {
			return v
		}
		return wire.NewMsg(map[int][]any{})
	case c == dialect.BuiltinVector2:
		return wire.VarValueVector2(0, 0)
	case c == dialect.BuiltinVector3:
		return wire.VarValueVector3(0, 0, 0)
	case c == dialect.BuiltinQuaternion:
		return wire.VarValueQuaternion([]float64{0, 0, 0, 0})
	}
	return wire.NewMsg(map[int][]any{})
}

func decimalText(lit *ir.LiteralPayload) string {
	if lit.Neg && !strings.HasPrefix(lit.Text, "-") {
		return "-" + lit.Text
	}
	return lit.Text
}

func parseIntLiteral(s string, neg bool) (int64, bool) {
	t := strings.ReplaceAll(s, "_", "")
	t = strings.TrimSpace(t)
	if neg && !strings.HasPrefix(t, "-") {
		t = "-" + t
	}
	n, err := strconv.ParseInt(t, 0, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func parseFloatLiteral(s string, neg bool) (float64, bool) {
	t := strings.ReplaceAll(s, "_", "")
	t = strings.TrimSpace(t)
	if neg && !strings.HasPrefix(t, "-") {
		t = "-" + t
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

// unquoteString decodes a quoted literal string token. Falls back
// to quote-stripping when strconv cannot decode the form.
func unquoteString(s string) string {
	if len(s) >= 2 && s[0] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func decodeRuneLiteral(s string) rune {
	t := strings.Trim(s, "'`\"")
	if u, err := strconv.Unquote(s); err == nil {
		t = u
	}
	for _, r := range t {
		return r
	}
	return 0
}

// parseColorLiteral decodes #RGB/#RGBA/#RRGGBB/#RRGGBBAA to the
// stock signed-int carrier value (alpha appended when absent).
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
