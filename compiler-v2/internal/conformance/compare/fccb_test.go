package compare

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractAndCompareFCCBSummary(t *testing.T) {
	comp, err := os.ReadFile(filepath.Join("..", "testdata", "mini.stock.Comp.fcc.fccb.bin"))
	if err != nil { t.Fatal(err) }
	alias, err := os.ReadFile(filepath.Join("..", "testdata", "mini.stock.Alias.fcc.fccb.bin"))
	if err != nil { t.Fatal(err) }

	a, err := ExtractFCCBSummary(alias)
	if err != nil { t.Fatal(err) }
	if a.Path != "./Assets/Alias.fcc" || a.F1Size == 0 || a.F1SHA256 == "" {
		t.Fatalf("%+v", a)
	}
	c, err := ExtractFCCBSummary(comp)
	if err != nil { t.Fatal(err) }
	if c.Path != "./Assets/Comp.fcc" {
		t.Fatalf("%+v", c)
	}

	eq, reasons := CompareFCCBSummary(a, a)
	if !eq { t.Fatalf("self not equal: %v", reasons) }
	eq2, _ := CompareFCCBSummary(a, c)
	if eq2 { t.Fatalf("expected different") }
}
