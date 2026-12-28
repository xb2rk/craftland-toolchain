package contract

import "testing"

func TestSumSHA256_Deterministic(t *testing.T) {
	a := SumSHA256([]byte("hello"))
	b := SumSHA256([]byte("hello"))
	c := SumSHA256([]byte("hello2"))
	if a != b {
		t.Fatalf("same input must produce same digest")
	}
	if a == c {
		t.Fatalf("different input should produce different digest")
	}
	if a.IsZero() {
		t.Fatalf("digest should not be zero")
	}
	if a.String() == "" || len(a.String()) != 64 {
		t.Fatalf("hex digest: %q", a.String())
	}
}

func TestSumParts_LengthPrefixed(t *testing.T) {
	// ["ab","c"] must differ from ["a","bc"].
	abC := SumParts([]byte("ab"), []byte("c"))
	aBC := SumParts([]byte("a"), []byte("bc"))
	if abC == aBC {
		t.Fatalf("length-prefixing must prevent ambiguity")
	}
	if SumParts() == (Digest{}) {
		t.Fatalf("empty parts should still produce a digest")
	}
}

func TestSortedKeys(t *testing.T) {
	got := SortedKeys(map[string]int{"b": 1, "a": 2})
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("SortedKeys=%v want [a b]", got)
	}
	if got := SortedKeys(map[string]int(nil)); len(got) != 0 {
		t.Fatalf("SortedKeys(nil)=%v want empty", got)
	}
}

func TestCollector(t *testing.T) {
	var c Collector
	c.Error(RuleSourceRead, PhaseSource, Span{Path: "a.fcg"}, "boom")
	c.Add(Diagnostic{Rule: "warn", Severity: SeverityWarning, Phase: PhaseFrontend, Message: "w"})
	items := c.Items()
	if len(items) != 2 {
		t.Fatalf("len=%d want 2", len(items))
	}
	if !c.HasErrors() {
		t.Fatalf("expected errors")
	}
	items[0].Message = "mutated"
	if c.Items()[0].Message != "boom" {
		t.Fatalf("Items must return a copy")
	}
	var nilC *Collector
	nilC.Add(Diagnostic{})
	if nilC.HasErrors() || nilC.Items() != nil {
		t.Fatalf("nil collector must be safe")
	}
}
