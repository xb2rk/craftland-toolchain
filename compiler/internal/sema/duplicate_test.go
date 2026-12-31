package sema

import (
	"path/filepath"
	"testing"
)

// TestCheckerDuplicateIdentifiers pins stock duplicate- and
// missing-identifier verdicts over the data-driven cases in
// testdata/corpus_v1/sema-duplicate-identifiers (see its
// cases.json for the probed semantics). Each case dir is one
// tiny project; the verdict is reject-vs-accept only —
// diagnostic rule text/counts are deliberately not pinned.
// The execution harness is harness_test.go.
func TestCheckerDuplicateIdentifiers(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-duplicate-identifiers")
	cases := loadVerdictCases(t, filepath.Join(root, "cases.json"))
	runDirVerdicts(t, root, cases)
}
