package emit

import (
	"testing"

	"craftland/compiler/internal/ir"
)

// TestHeaderTablesCoverAllKinds pins both Inc3 tables in
// white-box form: the assembly handler rows carry unique
// provenance and cover every ir.HeaderKind, and the generic
// pre-pass collect rows cover every kind too — a kind whose
// field/event types were never walked would silently lose
// its generic declarations without this test.
func TestHeaderTablesCoverAllKinds(t *testing.T) {
	seen := map[ir.HeaderKind]bool{}
	ruleIDs := map[string]bool{}
	for _, r := range assemblyHeaderRows {
		if seen[r.Kind] {
			t.Errorf("assemblyHeaderRows duplicate kind %d", r.Kind)
		}
		seen[r.Kind] = true
		rule := r.Row.Rule
		if rule.ID == "" || rule.Why == "" || rule.Source == "" {
			t.Errorf("assemblyHeaderRows kind %d: empty Rule %+v", r.Kind, rule)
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

	seenCollect := map[ir.HeaderKind]bool{}
	for _, r := range genericCollectRows {
		if seenCollect[r.Kind] {
			t.Errorf("genericCollectRows duplicate kind %d", r.Kind)
		}
		if r.Collect == nil {
			t.Errorf("genericCollectRows kind %d has nil Collect", r.Kind)
		}
		seenCollect[r.Kind] = true
	}
	for _, k := range ir.AllHeaderKinds() {
		if !seenCollect[k] {
			t.Errorf("genericCollectRows missing kind %d", k)
		}
	}
}
