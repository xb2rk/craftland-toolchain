package contract_test

import (
	"reflect"
	"testing"

	"craftland/compiler/internal/contract"
)

type ruleCtx struct{ n int }

func TestRunOrderedFirstDecisionWins(t *testing.T) {
	rows := []contract.Row[ruleCtx, string]{
		{Rule: contract.Rule{ID: "r1", Why: "never", Source: "test"}, Try: func(c ruleCtx) (string, bool) { return "", false }},
		{Rule: contract.Rule{ID: "r2", Why: "accepts even", Source: "test"}, Try: func(c ruleCtx) (string, bool) {
			if c.n%2 == 0 {
				return "even", true
			}
			return "", false
		}},
		{Rule: contract.Rule{ID: "r3", Why: "accepts all", Source: "test"}, Try: func(c ruleCtx) (string, bool) { return "any", true }},
	}

	v, rule, ok := contract.RunOrdered(ruleCtx{n: 4}, rows)
	if !ok || v != "even" || rule.ID != "r2" {
		t.Fatalf("even ctx: got (%q, %q, %v), want (even, r2, true)", v, rule.ID, ok)
	}
	v, rule, ok = contract.RunOrdered(ruleCtx{n: 3}, rows)
	if !ok || v != "any" || rule.ID != "r3" {
		t.Fatalf("odd ctx: got (%q, %q, %v), want (any, r3, true)", v, rule.ID, ok)
	}
	if _, _, ok := contract.RunOrdered(ruleCtx{n: 1}, rows[:2]); ok {
		t.Fatal("no deciding row: got ok=true, want false")
	}
}

func TestFilterPreservesOrder(t *testing.T) {
	rows := []contract.Rule{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	got := contract.Filter(rows, func(r contract.Rule) bool { return r.ID != "b" })
	want := []contract.Rule{{ID: "a"}, {ID: "c"}, {ID: "d"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Filter: got %+v, want %+v", got, want)
	}
}
