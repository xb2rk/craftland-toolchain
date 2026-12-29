package lower

import (
	"testing"

	"craftland/compiler/internal/ir"
)

// TestHeaderRowsProvenanceAndCoverage pins lower's header
// table in white-box form: every ir.HeaderKind has exactly
// one row and every row carries unique, non-empty provenance.
func TestHeaderRowsProvenanceAndCoverage(t *testing.T) {
	seen := map[ir.HeaderKind]bool{}
	ruleIDs := map[string]bool{}
	for _, r := range headerRows {
		if seen[r.Kind] {
			t.Errorf("headerRows duplicate kind %d", r.Kind)
		}
		seen[r.Kind] = true
		rule := r.Row.Rule
		if rule.ID == "" || rule.Why == "" || rule.Source == "" {
			t.Errorf("headerRows kind %d: empty Rule %+v", r.Kind, rule)
		}
		if ruleIDs[rule.ID] {
			t.Errorf("headerRows duplicate rule ID %q", rule.ID)
		}
		ruleIDs[rule.ID] = true
	}
	for _, k := range ir.AllHeaderKinds() {
		if !seen[k] {
			t.Errorf("headerRows missing kind %d", k)
		}
	}
}
