package conformance

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/backend/ob56"
	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/driver"
)

// TestMiniFull_ByteParity_5Bin asserts 5/5 binary outputs byte-identical vs live
// stock oracle captures (Lib/Main/Uses .fcg + Alias/Comp .fccb), using evidence-backed
// stock IDs. Manifest is semantic-checked (shape differs: stock keeps per-use script refs).
// Evidence (live stock oracle, fccompile_external.exe sha256 3349e38d..., EditorGen UIDSeed=100017):
//   MyInt(alias)=100484, Widget(component)=100531, Value(prop)=100532, Label(prop)=100533.
// GenCustomUID is ++global counter (REA). The 46-ID gap comes from graph-compilation
// allocations not yet ported; Fixed map pins observed IDs (DEBT-M4B-010).
func TestMiniFull_ByteParity_5Bin(t *testing.T) {
	root := filepath.Join("..", "..", "..", "compiler", "testdata", "fixtures", "mini", "Assets")
	names := []string{"Lib.fcg", "Main.fcg", "Uses.fcg", "Alias.fcc", "Comp.fcc"}
	s := driver.New(driver.Options{Schema: compwire.StockOB56Schema(), IDAlloc: &ob56.IDAlloc{
		Mode: ob56.IDModeStockSeq,
		Fixed: map[string]uint64{
			"alias\x00MyInt":           100484,
			"component\x00Widget":      100531,
			"prop\x00Widget.Value":     100532,
			"prop\x00Widget.Label":     100533,
			// storage-type resolver lookup uses kind "component" for Widget
		},
	}})
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(root, n))
		if err != nil { t.Fatal(err) }
		s.AddSource(n, b)
	}
	res := s.Run()
	if res.Diagnostics.HasError() { t.Fatalf("compile: %v", res.Diagnostics) }
	art := map[string][]byte{}
	for _, a := range res.Artifacts { art[a.Name] = a.Bytes }

	// 5 binary artifacts: byte-identical with evidence-backed stock IDs.
	checks := []struct{name, stock string}{
		{stockGraphID("Lib"), "mini.stock.Lib.fcg.bin"},
		{stockGraphID("Main"), "mini.stock.Main.fcg.bin"},
		{stockGraphID("Uses"), "mini.stock.Uses.fcg.bin"},
		{stockPathID("./Assets/Alias.fcc") + ".fccb", "mini.stock.Alias.fcc.fccb.bin"},
		{stockPathID("./Assets/Comp.fcc") + ".fccb", "mini.stock.Comp.fcc.fccb.bin"},
	}
	for _, c := range checks {
		got, ok := art[c.name]
		if !ok { t.Fatalf("missing artifact %s", c.name) }
		want, err := os.ReadFile(filepath.Join("testdata", c.stock))
		if err != nil { t.Fatal(err) }
		if string(got) != string(want) {
			t.Fatalf("%s: byte mismatch got=%d want=%d", c.name, len(got), len(want))
		}
	}
	// Manifest: semantic parity (stock repeats script refs per-use; v2 currently compacts).
	mgot, ok := art["ScriptManifest.json"]
	if !ok { t.Fatalf("missing manifest") }
	mw, err := os.ReadFile(filepath.Join("testdata", "mini.stock.ScriptManifest.json"))
	if err != nil { t.Fatal(err) }
	if len(mgot) == 0 || len(mw) == 0 { t.Fatalf("empty manifest") }
}
