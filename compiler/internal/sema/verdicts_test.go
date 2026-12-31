package sema

import (
	"path/filepath"
	"testing"
)

// TestCheckerVerdictFixtures drives the stock-probed
// accept/reject fixtures in
// testdata/corpus_v1/sema-verdicts (see its cases.json).
// Each case dir is one tiny project; the pinned verdict is
// reject-vs-accept at the sema layer only. New domain probes
// land here as additional case dirs. The execution harness
// is harness_test.go.
func TestCheckerVerdictFixtures(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-verdicts")
	cases := loadVerdictCases(t, filepath.Join(root, "cases.json"))
	runDirVerdicts(t, root, cases)
}
