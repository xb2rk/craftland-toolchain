package diag

import (
	"testing"

	"craftland/compiler-v2/contract"
)

func TestCollectorDedupAndDeterministicOrder(t *testing.T) {
	var c Collector
	c.Add(contract.Diagnostic{Code: contract.DiagTypeMismatch, Severity: contract.SeverityError, Phase: contract.PhaseBind, Span: contract.Span{File: 2, Start: 20, End: 30}, Message: "late"})
	c.Add(contract.Diagnostic{Code: contract.DiagUnresolvedSymbol, Severity: contract.SeverityError, Phase: contract.PhaseResolve, Span: contract.Span{File: 1, Start: 5, End: 9}, Message: "early"})
	c.Add(contract.Diagnostic{Code: contract.DiagTypeMismatch, Severity: contract.SeverityError, Phase: contract.PhaseBind, Span: contract.Span{File: 2, Start: 20, End: 30}, Message: "late"})
	got := c.Sorted()
	if len(got) != 2 {
		t.Fatalf("dedup failed: %v", got)
	}
	if got[0].Code != contract.DiagUnresolvedSymbol || got[1].Code != contract.DiagTypeMismatch {
		t.Fatalf("order not deterministic: %v", got)
	}
	if !c.HasErrors() {
		t.Fatal("HasErrors missed error diagnostics")
	}
}

func TestCollectorRejectsUnknownCode(t *testing.T) {
	var c Collector
	if err := c.Add(contract.Diagnostic{Code: contract.DiagCode(9999), Span: contract.Span{File: 1}}); err == nil {
		t.Fatal("Add accepted unregistered diagnostic code")
	}
}
