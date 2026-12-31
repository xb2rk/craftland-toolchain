package sema

import (
	"path/filepath"
	"testing"
)

// TestBuiltinMethodsStockVerdicts pins stock verdicts for
// builtin List/Map/Strings method calls and async start/wait
// shapes (matrix.json, probed 2026-12-30 against fccompile
// dac143c3). Builtin signatures are the verbatim release
// header lines in builtin/ stubs; each case compiles against
// them at the sema layer (accept = clean check). The
// execution harness is harness_test.go.
func TestBuiltinMethodsStockVerdicts(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-builtin-methods")
	cases := loadVerdictCases(t, filepath.Join(root, "matrix.json"))
	names := []string{"List.fcc", "Map.fcc", "Strings.fcc", "StdLibrary.fcc"}
	stubs := loadBuiltinStubs(t, filepath.Join(root, "builtin"), names...)
	runInlineVerdicts(t, cases, stubs, names, inlineVerdictOpts{})
}
