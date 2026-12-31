package sema

import (
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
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

	// Header-check rows (Phase 8R Inc3): same provenance shape,
	// and the kind-name list is pinned in dispatcher order —
	// adding an ast header decl kind updates this list, the
	// table, and ir.AllHeaderKinds in the same commit.
	headerIDs := make([]string, 0, len(headerCheckRows))
	headerRules := make([]contract.Rule, 0, len(headerCheckRows))
	for _, r := range headerCheckRows {
		headerIDs = append(headerIDs, r.Row.Rule.ID)
		headerRules = append(headerRules, r.Row.Rule)
	}
	checkRules(t, "headerCheckRows", headerIDs, headerRules)

	// Literal-cast rows (Phase 8R Inc5): same provenance shape;
	// row order/verdicts are pinned behaviourally by TestCast.
	litCastIDs := make([]string, 0, len(litCastRows))
	for _, r := range litCastRows {
		litCastIDs = append(litCastIDs, r.Rule.ID)
	}
	checkRules(t, "litCastRows", litCastIDs, rulesOf(litCastRows))

	// Operator rows (Phase 8R Inc6): same provenance shape;
	// row order/verdicts are pinned behaviourally by
	// TestUnaryResult/TestBinaryResult*/TestVectorBinaryResult.
	binIDs := make([]string, 0, len(binaryOpRows))
	for _, r := range binaryOpRows {
		binIDs = append(binIDs, r.Rule.ID)
	}
	checkRules(t, "binaryOpRows", binIDs, rulesOf(binaryOpRows))
	unIDs := make([]string, 0, len(unaryOpRows))
	for _, r := range unaryOpRows {
		unIDs = append(unIDs, r.Rule.ID)
	}
	checkRules(t, "unaryOpRows", unIDs, rulesOf(unaryOpRows))
	// Table order pinned (the Graph fallback row is keyed by
	// nothing and stays out of the kind list).
	wantKinds := []dialect.HeaderKind{
		dialect.HeaderFunc, dialect.HeaderEvent, dialect.HeaderTuple,
		dialect.HeaderComponent, dialect.HeaderEnum, dialect.HeaderAlias,
		dialect.HeaderDefine, dialect.HeaderFuncPoint, dialect.HeaderDeclareGraph,
	}
	gotKinds := HeaderDeclKinds()
	if len(gotKinds) != len(wantKinds) {
		t.Fatalf("HeaderDeclKinds = %v, want %v", gotKinds, wantKinds)
	}
	for i, want := range wantKinds {
		if gotKinds[i] != want {
			t.Errorf("HeaderDeclKinds[%d] = %d, want %d (all: %v)", i, gotKinds[i], want, gotKinds)
		}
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
