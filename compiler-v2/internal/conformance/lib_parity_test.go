package conformance

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/conformance/compare"
	"craftland/compiler-v2/internal/driver"
)

// TestMiniLib_SummaryParity compiles the real mini Lib.fcg with v2 and compares
// a fact-backed summary against the stock-compiled Lib graph.
//
// This is NOT full byte parity (spans/IDs/body encoding still differ; see
// DEBT-M4B-003/004/005). It is a real end-to-end gate that proves: v2 parses
// real mini source, emits stock-schema graph envelope, and matches stock on the
// confirmed summary fields (name, f6, node names/f3, graph ID).
func TestMiniLib_SummaryParity(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "compiler", "testdata", "fixtures", "mini", "Assets", "Lib.fcg"))
	if err != nil {
		t.Fatal(err)
	}
	s := driver.New(driver.Options{Schema: compwire.StockOB56Schema()})
	s.AddSource("Lib.fcg", src)
	res := s.Run()
	if res.Diagnostics.HasError() {
		t.Fatalf("compile: %v", res.Diagnostics)
	}

	var graph []byte
	for _, a := range res.Artifacts {
		if a.Name != "ScriptManifest.json" {
			graph = a.Bytes
		}
	}
	if len(graph) == 0 {
		t.Fatal("no graph artifact")
	}

	stock, err := os.ReadFile(filepath.Join("testdata", "mini.stock.Lib.fcg.bin"))
	if err != nil {
		t.Fatal(err)
	}

	sg, err := compare.ExtractGraphSummary(stock)
	if err != nil {
		t.Fatalf("stock summary: %v", err)
	}
	vg, err := compare.ExtractGraphSummary(graph)
	if err != nil {
		t.Fatalf("v2 summary: %v", err)
	}

	eq, reasons := compare.CompareGraphSummary(vg, sg)
	if !eq {
		t.Fatalf("summary mismatch: %v", reasons)
	}

	// Graph ID must match stock (base64url prefix+path, observed).
	if vg.GraphID != sg.GraphID {
		t.Fatalf("graph id mismatch: v2=%s stock=%s", vg.GraphID, sg.GraphID)
	}
}
