package emit

import (
	"testing"

	"craftland/compiler/internal/ir"
)

// TestHeaderTablesCoverAllKinds pins the Inc3/Inc9 header
// tables in white-box form: the assembly handler rows carry
// unique provenance and cover every ir.HeaderKind. (The
// generic collect table is gone: collectHeaderGenerics walks
// payload type positions directly, pinned behaviourally by
// TestGenericsCollectedAtEncode.)
func TestHeaderTablesCoverAllKinds(t *testing.T) {
	seen := map[ir.HeaderKind]bool{}
	ruleIDs := map[string]bool{}
	for _, r := range assemblyHeaderRows {
		if seen[r.Key] {
			t.Errorf("assemblyHeaderRows duplicate kind %d", r.Key)
		}
		seen[r.Key] = true
		rule := r.Row.Rule
		if rule.ID == "" || rule.Why == "" || rule.Source == "" {
			t.Errorf("assemblyHeaderRows kind %d: empty Rule %+v", r.Key, rule)
		}
		if ruleIDs[rule.ID] {
			t.Errorf("assemblyHeaderRows duplicate rule ID %q", rule.ID)
		}
		ruleIDs[rule.ID] = true
	}
	for _, k := range ir.AllHeaderKinds() {
		if !seen[k] {
			t.Errorf("assemblyHeaderRows missing kind %d", k)
		}
	}
}
