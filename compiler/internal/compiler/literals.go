package compiler

import (
	"strconv"
	"strings"
)

type locStringIR struct {
	text, arguments typedOperand
}

var fCGStringEscapes = strings.NewReplacer("\\n", "\n", "\\t", "\t", "\\\"", "\"")

func stringLiteralValue(text string) (string, bool) {
	if len(text) < 2 || text[0] != text[len(text)-1] || (text[0] != '"' && text[0] != '\x60') {
		return "", false
	}
	return fCGStringEscapes.Replace(text[1 : len(text)-1]), true
}

func parseIntegerLiteral(text string) (int64, bool) {
	if n, err := strconv.ParseInt(text, 0, 64); err == nil {
		return n, true
	}
	n, err := strconv.ParseInt(text, 10, 64)
	return n, err == nil
}

// The stock color carrier is a signed int32 with RGBA bytes. RGB literals
// get opaque alpha before the signed value is encoded in VarValue.
func parseColorLiteral(text string) (int64, bool) {
	hex, ok := strings.CutPrefix(text, "#")
	if !ok || len(hex) != 6 && len(hex) != 8 {
		return 0, false
	}
	if len(hex) == 6 {
		hex += "ff"
	}
	color, err := strconv.ParseUint(hex, 16, 32)
	return int64(int32(color)), err == nil
}
