// Package cliteral is the single decoder for FC source literal
// tokens (ints, colors, strings). Bind uses it to compute constant
// values and element facts; emit uses it to encode those same
// tokens to wire values. One implementation keeps the two stages
// from drifting on edge cases (signs, hex, raw strings).
package cliteral

import (
	"strconv"
	"strings"
)

// Int parses a decimal/hex integer literal token, tolerating
// underscores, surrounding space and an explicit sign (unary-minus
// folds produce signed texts like "-12").
func Int(text string) (int64, error) {
	clean := strings.ReplaceAll(strings.TrimSpace(text), "_", "")
	neg := false
	if strings.HasPrefix(clean, "-") {
		neg, clean = true, clean[1:]
	} else if strings.HasPrefix(clean, "+") {
		clean = clean[1:]
	}
	var n int64
	var err error
	if strings.HasPrefix(clean, "0x") || strings.HasPrefix(clean, "0X") {
		n, err = strconv.ParseInt(clean[2:], 16, 64)
	} else {
		n, err = strconv.ParseInt(clean, 10, 64)
	}
	if err != nil {
		return 0, err
	}
	if neg {
		n = -n
	}
	return n, nil
}

// Color parses #RGB/#RGBA/#RRGGBB/#RRGGBBAA into the signed int32
// stock color carrier (RGB forms get opaque alpha).
func Color(text string) (int64, bool) {
	hexStr, ok := strings.CutPrefix(text, "#")
	if !ok {
		return 0, false
	}
	switch len(hexStr) {
	case 3:
		hexStr = string([]byte{hexStr[0], hexStr[0], hexStr[1], hexStr[1], hexStr[2], hexStr[2]}) + "ff"
	case 4:
		hexStr = string([]byte{hexStr[0], hexStr[0], hexStr[1], hexStr[1], hexStr[2], hexStr[2], hexStr[3], hexStr[3]})
	case 6:
		hexStr += "ff"
	case 8:
	default:
		return 0, false
	}
	v, err := strconv.ParseUint(hexStr, 16, 32)
	return int64(int32(v)), err == nil
}

// String resolves a quoted or raw source string token to its
// value. Interpreted strings follow Go syntax; anything else
// falls back to trimming the quotes and resolving common escapes.
func String(raw string) string {
	if len(raw) >= 2 && raw[0] == '`' && raw[len(raw)-1] == '`' {
		return raw[1 : len(raw)-1]
	}
	if unq, err := strconv.Unquote(raw); err == nil {
		return unq
	}
	s := strings.Trim(raw, `"`)
	repl := strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\r`, "\r", `\"`, `"`, `\\`, `\`)
	return repl.Replace(s)
}
