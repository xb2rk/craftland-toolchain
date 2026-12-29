package sema

import (
	"testing"

	"craftland/compiler/internal/contract"
)

// TestRuleTablesProvenance pins the contract.Rule ratchet for
// the three migrated tables: every row carries a unique ID and
// a non-empty Why/Source, so provenance stays machine-checked
// data instead of comment-only memory. Row order itself is
// pinned by the behavioural tests (TestCast, member/resolution
// suites); this test only guards the metadata shape.
func TestRuleTablesProvenance(t *testing.T) {
	castIDs := make([]string, 0, len(castRules))
	for _, r := range castRules {
		castIDs = append(castIDs, r.Rule.ID)
	}
	checkRules(t, "castRules", castIDs, rulesOf(castRules))

	memberIDs := make([]string, 0)
	for _, r := range memberRulesList() {
		memberIDs = append(memberIDs, r.Rule.ID)
	}
	checkRules(t, "memberRulesList", memberIDs, rulesOf(memberRulesList()))

	attemptIDs := make([]string, 0, len(attemptMatrix))
	attemptRules := make([]contract.Rule, 0, len(attemptMatrix))
	for _, at := range attemptMatrix {
		attemptIDs = append(attemptIDs, at.Rule.ID)
		attemptRules = append(attemptRules, at.Rule)
	}
	checkRules(t, "attemptMatrix", attemptIDs, attemptRules)

	if got := len(attemptsFor(ResolveTypeName)); got != 15 {
		t.Errorf("attemptsFor(ResolveTypeName) = %d rows, want 15", got)
	}
	if got := len(attemptsFor(ResolveEnumDecl)); got != 3 {
		t.Errorf("attemptsFor(ResolveEnumDecl) = %d rows, want 3", got)
	}
}

func checkRules(t *testing.T, table string, ids []string, rules []contract.Rule) {
	t.Helper()
	seen := map[string]bool{}
	for i, r := range rules {
		if r.ID == "" || r.Why == "" || r.Source == "" {
			t.Errorf("%s row %d: empty Rule field: %+v", table, i, r)
			continue
		}
		if seen[r.ID] {
			t.Errorf("%s: duplicate rule ID %q", table, r.ID)
		}
		seen[r.ID] = true
	}
	if len(ids) != len(rules) {
		t.Errorf("%s: %d IDs vs %d rules", table, len(ids), len(rules))
	}
}

func rulesOf[C, T any](rows []contract.Row[C, T]) []contract.Rule {
	out := make([]contract.Rule, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Rule)
	}
	return out
}
