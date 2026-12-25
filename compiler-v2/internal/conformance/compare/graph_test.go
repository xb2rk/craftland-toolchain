package compare

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractAndCompareStockGraphSummary(t *testing.T) {
	// Real stock-compiled graphs (captured mini fixture, F-M4B-002).
	lib, err := os.ReadFile(filepath.Join("..", "testdata", "mini.stock.Lib.fcg.bin"))
	if err != nil {
		t.Fatal(err)
	}
	mainB, err := os.ReadFile(filepath.Join("..", "testdata", "mini.stock.Main.fcg.bin"))
	if err != nil {
		t.Fatal(err)
	}
	uses, err := os.ReadFile(filepath.Join("..", "testdata", "mini.stock.Uses.fcg.bin"))
	if err != nil {
		t.Fatal(err)
	}

	gsLib, err := ExtractGraphSummary(lib)
	if err != nil {
		t.Fatalf("lib: %v", err)
	}
	if gsLib.Name != "Lib" || gsLib.F6 != 21 {
		t.Fatalf("lib summary: %+v", gsLib)
	}
	// Observed: f3 (Count decl) + 2 f4 nodes (GetCount, SetCount) = 3 node entries.
	if len(gsLib.Nodes) != 3 {
		t.Fatalf("lib nodes=%d: %+v", len(gsLib.Nodes), gsLib.Nodes)
	}
	if gsLib.Nodes[0].Name != "Count" || gsLib.Nodes[1].Name != "GetCount" || gsLib.Nodes[2].Name != "SetCount" {
		t.Fatalf("lib node names: %+v", gsLib.Nodes)
	}

	gsMain, err := ExtractGraphSummary(mainB)
	if err != nil {
		t.Fatalf("main: %v", err)
	}
	if gsMain.Name != "Main" {
		t.Fatalf("main name=%q", gsMain.Name)
	}
	if len(gsMain.Nodes) == 0 {
		t.Fatalf("main nodes empty")
	}

	gsUses, err := ExtractGraphSummary(uses)
	if err != nil {
		t.Fatalf("uses: %v", err)
	}
	if gsUses.Name != "Uses" {
		t.Fatalf("uses name=%q", gsUses.Name)
	}

	// Self-compare is equal.
	eq, reasons := CompareGraphSummary(gsLib, gsLib)
	if !eq {
		t.Fatalf("self compare not equal: %v", reasons)
	}
	// Different graphs differ.
	eq2, _ := CompareGraphSummary(gsLib, gsMain)
	if eq2 {
		t.Fatalf("expected lib!=main")
	}
	_ = gsUses
}
