package diag

import (
	"testing"

	"craftland/compiler2/internal/contract"
)

func TestCollectorDedupAndSort(t *testing.T) {
	c := New()
	c.Errorf("b-code", "B.fcg", contract.Span{Line: 2, Col: 1}, "second")
	c.Errorf("a-code", "A.fcg", contract.Span{Line: 9, Col: 1}, "first file")
	c.Errorf("a-code", "A.fcg", contract.Span{Line: 9, Col: 1}, "first file") // duplicate
	c.Errorf("a-code", "A.fcg", contract.Span{Line: 1, Col: 5}, "earlier line")
	ds := c.Diagnostics()
	if len(ds) != 3 {
		t.Fatalf("dedup failed: %d diags %+v", len(ds), ds)
	}
	if ds[0].Span.Line != 1 || ds[1].Message != "first file" || ds[2].File != "B.fcg" {
		t.Fatalf("sort order wrong: %+v", ds)
	}
	if !c.HasErrors() || c.Len() != 3 {
		t.Fatalf("hasErrors=%v len=%d", c.HasErrors(), c.Len())
	}
}

func TestCollectorMerge(t *testing.T) {
	a := New()
	b := New()
	a.Errorf("x", "A.fcg", contract.Span{Line: 1}, "one")
	b.Errorf("y", "B.fcg", contract.Span{Line: 1}, "two")
	b.Errorf("x", "A.fcg", contract.Span{Line: 1}, "one")
	a.Merge(b)
	if a.Len() != 2 {
		t.Fatalf("merge+dedup len=%d want 2", a.Len())
	}
}
