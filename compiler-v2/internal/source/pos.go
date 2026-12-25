package source

import "craftland/compiler-v2/internal/diag"

// LineCol returns 1-based line and column for a pos.
// Pos already carries line/col from parsing; keep function for call sites.
func LineCol(_ File, pos diag.Pos) (line, col int) {
	line, col = int(pos.Line), int(pos.Col)
	if line <= 0 {
		line = 1
	}
	if col <= 0 {
		col = 1
	}
	return line, col
}
