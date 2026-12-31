package sema

import (
	"path/filepath"
	"testing"
)

// TestOperatorVerdicts pins stock operator/cast verdicts
// (matrix.json in testdata/corpus_v1/sema-ops, probed
// against stock fccompile 2026-12-31): unary families and
// their operand restrictions, binary bitwise/shift
// folding, permissive conditions, and cast rejection
// families. Builtin stubs are the sema-visibility ones.
// The execution harness is harness_test.go.
func TestOperatorVerdicts(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-ops")
	cases := loadVerdictCases(t, filepath.Join(root, "matrix.json"))
	names := []string{"Convert.fcc", "List.fcc", "Strings.fcc", "StdLibrary.fcc", "Collection.fcc", "Math.fcc"}
	stubs := loadBuiltinStubs(t, filepath.Join("..", "..", "testdata", "corpus_v1", "sema-visibility", "builtin"), names...)
	runInlineVerdicts(t, cases, stubs, names, inlineVerdictOpts{SortProject: true})
}
