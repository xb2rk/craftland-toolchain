package sema

import (
	"path/filepath"
	"testing"
)

// TestCompoundVerdicts pins stock compound-assignment
// verdicts (matrix.json in testdata/corpus_v1/
// sema-compound, probed against stock fccompile
// 2026-12-31, batch 4): local/graph-field/component-field/
// indexed targets x ops x value types, including the
// value-fit vs operator-error folding, the enum and
// BigFloat-mod exceptions, and bracket-anchored index
// key failures. Builtin stubs are the sema-visibility
// ones. The execution harness is harness_test.go.
func TestCompoundVerdicts(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-compound")
	cases := loadVerdictCases(t, filepath.Join(root, "matrix.json"))
	names := []string{"Convert.fcc", "List.fcc", "Strings.fcc", "StdLibrary.fcc", "Collection.fcc"}
	stubs := loadBuiltinStubs(t, filepath.Join("..", "..", "testdata", "corpus_v1", "sema-visibility", "builtin"), names...)
	runInlineVerdicts(t, cases, stubs, names, inlineVerdictOpts{SortProject: true})
}
