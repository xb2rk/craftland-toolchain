package conformance

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/conformance/compare"
	"craftland/compiler-v2/internal/driver"
)

func TestMiniAllGraphs_SummaryParity(t *testing.T) {
	root := filepath.Join("..", "..", "..", "compiler", "testdata", "fixtures", "mini", "Assets")
	names := []string{"Lib.fcg", "Main.fcg", "Uses.fcg", "Alias.fcc", "Comp.fcc"}
	s := driver.New(driver.Options{Schema: compwire.StockOB56Schema()})
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(root, n))
		if err != nil { t.Fatal(err) }
		s.AddSource(n, b)
	}
	res := s.Run()
	if res.Diagnostics.HasError() { t.Fatalf("compile: %v", res.Diagnostics) }

	stockFiles := map[string]string{
		"Lib":  "mini.stock.Lib.fcg.bin",
		"Main": "mini.stock.Main.fcg.bin",
		"Uses": "mini.stock.Uses.fcg.bin",
	}
	for graphName, stockFile := range stockFiles {
		wantID := stockGraphID(graphName)
		var got []byte
		for _, a := range res.Artifacts {
			if a.Name == wantID { got = a.Bytes; break }
		}
		if got == nil { t.Fatalf("missing graph %s (%s)", graphName, wantID) }
		stock, err := os.ReadFile(filepath.Join("testdata", stockFile))
		if err != nil { t.Fatal(err) }
		sg, err := compare.ExtractGraphSummary(stock)
		if err != nil { t.Fatalf("%s stock: %v", graphName, err) }
		vg, err := compare.ExtractGraphSummary(got)
		if err != nil { t.Fatalf("%s v2: %v", graphName, err) }
		eq, reasons := compare.CompareGraphSummary(vg, sg)
		if vg.GraphID != sg.GraphID { t.Fatalf("%s id mismatch v2=%s stock=%s", graphName, vg.GraphID, sg.GraphID) }
		if !eq { t.Fatalf("%s mismatch: %v", graphName, reasons) }
		t.Logf("%s OK (nodes=%d id match)", graphName, len(vg.Nodes))
	}
}

func stockGraphID(name string) string {
	prefix := []byte{0xBB,0xAD,0x73,0xE0,0x5C,0x3D}
	path := []byte("./Assets/" + name + ".fcg")
	b := append(append([]byte{}, prefix...), path...)
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	out := make([]byte, 0, (len(b)*4/3)+4)
	for i := 0; i < len(b); i += 3 {
		var n uint32
		remain := len(b) - i
		n |= uint32(b[i]) << 16
		if remain > 1 { n |= uint32(b[i+1]) << 8 }
		if remain > 2 { n |= uint32(b[i+2]) }
		out = append(out, alphabet[(n>>18)&63], alphabet[(n>>12)&63])
		if remain > 1 { out = append(out, alphabet[(n>>6)&63]) } else { out = append(out, '=') }
		if remain > 2 { out = append(out, alphabet[n&63]) } else { out = append(out, '=') }
	}
	return string(out)
}
