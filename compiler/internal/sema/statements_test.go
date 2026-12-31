package sema

import (
	"path/filepath"
	"testing"
)

// TestStatementVerdicts pins stock statement verdicts
// (matrix.json in testdata/corpus_v1/sema-statements, probed
// against stock fccompile 2026-12-31): permissive
// conditions, for-index/range typing, switch default
// placement, jump placement, compound/++/-- typing, and
// assignable target shapes. Builtin stubs are the
// sema-visibility ones (shared minimal headers). The
// execution harness is harness_test.go.
func TestStatementVerdicts(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-statements")
	cases := loadVerdictCases(t, filepath.Join(root, "matrix.json"))
	names := []string{"Convert.fcc", "List.fcc", "Strings.fcc", "StdLibrary.fcc", "Collection.fcc"}
	stubs := loadBuiltinStubs(t, filepath.Join("..", "..", "testdata", "corpus_v1", "sema-visibility", "builtin"), names...)
	runInlineVerdicts(t, cases, stubs, names, inlineVerdictOpts{})
}
