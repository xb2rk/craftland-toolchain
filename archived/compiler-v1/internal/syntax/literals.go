package syntax

import (
	"strconv"
	"strings"
)

// FCG literal syntax parsers shared by carrier classification,
// vector bind and enum decoding. They moved here from
// internal/compiler in V2-3e so the carrier package can depend on
// syntax instead of the pipeline.

var fcEscapes = strings.NewReplacer("\\n", "\n", "\\t", "\t", "\\\"", "\"")

// StringLiteralValue unquotes a double- or back-quoted FCG string
// literal.
func StringLiteralValue(text string) (string, bool) {
	if strings.Contains(text, "\\0") {
		return "", false
	}
	if len(text) < 2 || text[0] != text[len(text)-1] || (text[0] != '"' && text[0] != '\x60') {
		return "", false
	}
	return fcEscapes.Replace(text[1 : len(text)-1]), true
}

// ParseIntegerLiteral parses a decimal or 0x-prefixed integer literal.
func ParseIntegerLiteral(text string) (int64, bool) {
	if n, err := strconv.ParseInt(text, 0, 64); err == nil {
		return n, true
	}
	n, err := strconv.ParseInt(text, 10, 64)
	return n, err == nil
}

// ParseColorLiteral parses a #RGB/#RGBA/#RRGGBB/#RRGGBBAA literal into
// the signed int32 stock color carrier. RGB literals get opaque alpha.
func ParseColorLiteral(text string) (int64, bool) {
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
	color, err := strconv.ParseUint(hex, 16, 32)
	return int64(int32(color)), err == nil
}

// ParseFloatList extracts comma-separated floats inside {...} from a
// vector literal such as Vector3{1,2,3}.
func ParseFloatList(t string) ([]float64, bool) {
	i := strings.Index(t, "{")
	j := strings.LastIndex(t, "}")
	if i < 0 || j <= i {
		return nil, false
	}
	parts := strings.Split(t[i+1:j], ",")
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		f, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return nil, false
		}
		out = append(out, f)
	}
	return out, true
}
