package sema

import (
	"path/filepath"
	"testing"
)

// TestVisibilityVerdicts pins stock visibility verdicts
// (matrix.json in testdata/corpus_v1/sema-visibility, probed
// against stock fccompile): bare builtin names resolve only
// through an imported owning module, qualified names only
// through their alias, and unresolved heads/members report
// a single diagnostic at the name span. Builtin stubs in
// builtin/ mirror the real library headers' shapes. The
// execution harness is harness_test.go.
func TestVisibilityVerdicts(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-visibility")
	cases := loadVerdictCases(t, filepath.Join(root, "matrix.json"))
	names := []string{"Convert.fcc", "List.fcc", "Strings.fcc", "StdLibrary.fcc", "Collection.fcc"}
	stubs := loadBuiltinStubs(t, filepath.Join(root, "builtin"), names...)
	runInlineVerdicts(t, cases, stubs, names, inlineVerdictOpts{RequireCleanParse: true, SortProject: true})
}
