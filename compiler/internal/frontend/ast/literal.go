package ast

import (
	"strconv"
	"strings"

	"craftland/compiler/internal/dialect"
)

// ParseLiteralValue decodes one literal token spelling into its
// typed value. This is the single literal parse in the compiler
// : the lexer classifies spellings, the
// parser calls this once per literal, and sema/emit/wire only
// consume the result. Semantics are pinned by fresh stock
// probes (lab/stock-oracle fixtures I4P*, 2026-12-29):
//
//   - Integers use strconv base-0: 0x/0b/0o prefixes and legacy
//     leading-zero octal ("0123" = 83, probe I4P15); digits 8/9
//     in a leading-zero form fail (probe I4P1).
//   - Floats use strconv.ParseFloat, hex floats included
//     (probe I4P8). Overflow to ±Inf is a parse failure, as it
//     was in every historical per-stage parser.
//   - Decimal parts exist only for spellings stock's BigFloat
//     compiler accepts: plain decimal ints without leading zero
//     (probes I4P18/I4P21 reject "0123"/"0x10") and decimal
//     floats (probe I4P22: "0123.5" and "1_000" are fine).
//   - Strings decode escapes in both interpreted and raw form
//     (probe I4P19: a raw `raw\n` yields a newline) with the
//     STOCK escape set only: \" \n \t decode; every other
//     escape (\b \f \r \\ ...) stays literal backslash+char
//     (OB56 evidence: PVZ JsonUtil string literals — Go
//     strconv.Unquote semantics drift on \b\f\r\\).
//   - Colors expand #RGB/#RGBA/#RRGGBB/#RRGGBBAA exactly as the
//     historical emit parser did (probe I4P10 values match).
//
// neg is the parser-folded leading minus (basicLit); it is
// applied here so no consumer reattaches a sign to spelling.
func ParseLiteralValue(kind dialect.LiteralKind, text string, neg bool) dialect.LiteralValue {
	v := dialect.LiteralValue{Kind: kind}
	s := strings.ReplaceAll(text, "_", "")
	sign := ""
	if neg {
		sign = "-"
	}
	switch kind {
	case dialect.LitInt:
		p := &dialect.IntLit{}
		if n, err := strconv.ParseInt(sign+s, 0, 64); err == nil {
			p.I64, p.I64OK = n, true
		}
		p.Dec, p.DecOK = decimalIntParts(s, neg)
		v.Lit = p
	case dialect.LitFloat:
		p := &dialect.FloatLit{}
		if f, err := strconv.ParseFloat(sign+s, 64); err == nil {
			p.F64, p.F64OK = f, true
		}
		p.Dec, p.DecOK = decimalFloatParts(s, neg)
		v.Lit = p
	case dialect.LitString:
		v.Lit = &dialect.StringLit{Str: decodeStringLiteral(text)}
	case dialect.LitBool:
		v.Lit = &dialect.BoolLit{Bool: text == "true"}
	case dialect.LitRune:
		v.Lit = &dialect.RuneLit{Rune: decodeRuneLiteral(text)}
	case dialect.LitColor:
		c, ok := parseColorLiteral(text)
		v.Lit = &dialect.ColorLit{Color: c, ColorOK: ok}
	case dialect.LitImag:
		v.Lit = &dialect.ImagLit{}
	default:
		v.Lit = &dialect.NilLit{}
	}
	return v
}

// decimalIntParts returns exact decimal parts for a plain
// decimal integer spelling. Prefixed (0x/0b/0o) and
// leading-zero spellings are not decimal parts: stock's
// BigFloat compiler rejects them as uncompilable (probes
// I4P18/I4P21), while the int64 value still parses base-0.
func decimalIntParts(s string, neg bool) (dialect.Decimal, bool) {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return dialect.Decimal{}, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return dialect.Decimal{}, false
		}
	}
	return dialect.Decimal{Neg: neg, Digits: s, Exp: 0}, true
}

// decimalFloatParts returns exact decimal parts for a decimal
// float spelling ("1.50e3", ".5", "0123.5"). Hex-float and
// imaginary spellings are not decimal parts. The coefficient
// is the concatenated integer+fraction digits; Exp folds the
// fraction length and the e/E exponent.
func decimalFloatParts(s string, neg bool) (dialect.Decimal, bool) {
	if len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		return dialect.Decimal{}, false
	}
	mant, expPart := s, ""
	hadExp := false
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		mant, expPart, hadExp = s[:i], s[i+1:], true
	}
	exp10 := 0
	if hadExp {
		e, err := strconv.Atoi(expPart)
		if err != nil {
			return dialect.Decimal{}, false
		}
		exp10 = e
	}
	intPart, fracPart := mant, ""
	if i := strings.IndexByte(mant, '.'); i >= 0 {
		intPart, fracPart = mant[:i], mant[i+1:]
	}
	digits := intPart + fracPart
	if digits == "" {
		return dialect.Decimal{}, false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && c != '.' && c != 'e' && c != 'E' && c != '+' && c != '-' {
			return dialect.Decimal{}, false
		}
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return dialect.Decimal{}, false
		}
	}
	return dialect.Decimal{Neg: neg, Digits: digits, Exp: int32(exp10 - len(fracPart))}, true
}

// decodeStringLiteral decodes one string token spelling
// with the stock escape set (\" \n \t decode; any other
// escape sequence stays as literal backslash+char — OB56
// PVZ JsonUtil evidence: \\ stays two backslashes). Raw
// (backtick) spellings decode escapes in their content too
// (stock probe I4P19). Unterminated spellings fall back to
// the inner content (historical candidate behavior).
func decodeStringLiteral(s string) string {
	if len(s) >= 2 && (s[0] == '`' || s[0] == '"') && s[len(s)-1] == s[0] {
		return unescapeStockString(s[1 : len(s)-1])
	}
	return s
}

// unescapeStockString applies the stock escape set to a
// string body (quotes already stripped).
func unescapeStockString(content string) string {
	if !strings.ContainsRune(content, '\\') {
		return content
	}
	var b strings.Builder
	b.Grow(len(content))
	for i := 0; i < len(content); i++ {
		c := content[i]
		if c != '\\' || i+1 >= len(content) {
			b.WriteByte(c)
			continue
		}
		switch content[i+1] {
		case '"':
			b.WriteByte('"')
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		default:
			// Not a stock escape: keep both characters.
			b.WriteByte('\\')
			b.WriteByte(content[i+1])
		}
		i++
	}
	return b.String()
}

// decodeRuneLiteral decodes one rune token spelling to its
// first rune. The algorithm is the historical emit decode,
// moved to the single parse point unchanged: strip quote
// characters from both ends, unquote, else first rune of the
// remainder (0 when empty).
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

// parseColorLiteral expands a #hex color spelling to its
// sign-extended int32 value (historical emit algorithm,
// probe-pinned by I4P10): 3 digits expand each nibble and
// append alpha ff; 4 digits expand RGBA; 6 digits append ff;
// 8 digits are used as-is. Any other length is not a color.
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
