package diag

import (
	"testing"

	"craftland/compiler-v2/contract"
)

func TestCollectorDedupAndDeterministicOrder(t *testing.T) {
	var c Collector
	c.Add(contract.Diagnostic{Rule: contract.RuleAssignmentTypeNotMatch, Severity: contract.SeverityError, Phase: contract.PhaseBind, Span: contract.Span{File: 2, Start: 20, End: 30}, Message: "late"})
	c.Add(contract.Diagnostic{Rule: contract.RuleIdentifierUndefined, Severity: contract.SeverityError, Phase: contract.PhaseResolve, Span: contract.Span{File: 1, Start: 5, End: 9}, Message: "early"})
	c.Add(contract.Diagnostic{Rule: contract.RuleAssignmentTypeNotMatch, Severity: contract.SeverityError, Phase: contract.PhaseBind, Span: contract.Span{File: 2, Start: 20, End: 30}, Message: "late"})
	got := c.Sorted()
	if len(got) != 2 {
		t.Fatalf("dedup failed: %v", got)
	}
	if got[0].Rule != contract.RuleIdentifierUndefined || got[1].Rule != contract.RuleAssignmentTypeNotMatch {
		t.Fatalf("order not deterministic: %v", got)
	}
	if !c.HasErrors() {
		t.Fatal("HasErrors missed error diagnostics")
	}
}

func TestCollectorRejectsUnknownRule(t *testing.T) {
	var c Collector
	if err := c.Add(contract.Diagnostic{Rule: contract.RuleID(9999), Span: contract.Span{File: 1}}); err == nil {
		t.Fatal("Add accepted unregistered diagnostic rule")
	}
	if err := c.AddRule(contract.RuleID(9999), contract.Span{File: 1}); err == nil {
		t.Fatal("AddRule accepted unregistered diagnostic rule")
	}
}

func TestAddRuleFormatsCatalogTemplate(t *testing.T) {
	var c Collector
	span := contract.Span{File: 1, Start: 4, End: 9}
	if err := c.AddRule(contract.RuleAssignmentTypeNotMatch, span, "int", "Property"); err != nil {
		t.Fatal(err)
	}
	got := c.Sorted()
	if len(got) != 1 {
		t.Fatalf("expected 1 diagnostic, got %v", got)
	}
	want := "The assignment type does not match, it's expected to be int, but it's actually Property"
	if got[0].Message != want {
		t.Fatalf("formatted message = %q, want %q", got[0].Message, want)
	}
	if got[0].Rule.StockCode() != "Error_AssignmentTypeNotMatch" {
		t.Fatalf("stock code = %q", got[0].Rule.StockCode())
	}
}

func TestAddRuleArgMismatchFallsBack(t *testing.T) {
	var c Collector
	if err := c.AddRule(contract.RuleAssignmentTypeNotMatch, contract.Span{File: 1}, "only-one"); err != nil {
		t.Fatal(err)
	}
	got := c.Sorted()
	if len(got) != 1 || got[0].Rule != contract.RuleUnknownCompileFailure {
		t.Fatalf("expected UnknownCompileFailure fallback, got %v", got)
	}
}
