package conformance

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/conformance/compare"
	"craftland/compiler-v2/internal/driver"
)

// TestMiniFull_SemanticParity compiles the real mini fixture (3 graphs + 2 fcc
// + manifest) with v2 and compares all 6 outputs against stock-captured outputs.
//
// Scope (fact-backed): graph summary (name,f6,node names/f3,graphID), fccb
// semantic structure (path, type/prop/comp names+types+attrs), manifest
// GraphID2Path values + ModuleDepend. Raw byte parity is NOT claimed (IDs/spans
// differ; DEBT-M4B-005/010).
func TestMiniFull_SemanticParity(t *testing.T) {
	root := filepath.Join("..", "..", "..", "compiler", "testdata", "fixtures", "mini", "Assets")
	names := []string{"Lib.fcg", "Main.fcg", "Uses.fcg", "Alias.fcc", "Comp.fcc"}
	s := driver.New(driver.Options{Schema: compwire.StockOB56Schema()})
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(root, n))
		if err != nil {
			t.Fatal(err)
		}
		s.AddSource(n, b)
	}
	res := s.Run()
	if res.Diagnostics.HasError() {
		t.Fatalf("compile: %v", res.Diagnostics)
	}

	// index artifacts by name
	art := map[string][]byte{}
	for _, a := range res.Artifacts {
		art[a.Name] = a.Bytes
	}

	// graphs
	graphs := []struct{ name, stockFile string }{
		{"Lib", "mini.stock.Lib.fcg.bin"},
		{"Main", "mini.stock.Main.fcg.bin"},
		{"Uses", "mini.stock.Uses.fcg.bin"},
	}
	for _, g := range graphs {
		id := stockGraphID(g.name)
		got, ok := art[id]
		if !ok {
			t.Fatalf("missing graph artifact %s (%s)", g.name, id)
		}
		stock, err := os.ReadFile(filepath.Join("testdata", g.stockFile))
		if err != nil {
			t.Fatal(err)
		}
		sg, err := compare.ExtractGraphSummary(stock)
		if err != nil {
			t.Fatalf("%s stock summary: %v", g.name, err)
		}
		vg, err := compare.ExtractGraphSummary(got)
		if err != nil {
			t.Fatalf("%s v2 summary: %v", g.name, err)
		}
		eq, reasons := compare.CompareGraphSummary(vg, sg)
		if !eq || vg.GraphID != sg.GraphID {
			t.Fatalf("%s mismatch: reasons=%v v2ID=%s stockID=%s", g.name, reasons, vg.GraphID, sg.GraphID)
		}
	}

	// fccbs
	fccbs := []struct{ name, stockFile, idPath string }{
		{"Alias", "mini.stock.Alias.fcc.fccb.bin", "./Assets/Alias.fcc"},
		{"Comp", "mini.stock.Comp.fcc.fccb.bin", "./Assets/Comp.fcc"},
	}
	for _, f := range fccbs {
		// assembly artifact name is graphID(path)+.fccb
		// compute from path
		id := stockPathID(f.idPath) + ".fccb"
		got, ok := art[id]
		if !ok {
			// try to find by suffix
			for k := range art {
				t.Logf("have artifact: %s", k)
			}
			t.Fatalf("missing fccb %s (%s)", f.name, id)
		}
		stock, err := os.ReadFile(filepath.Join("testdata", f.stockFile))
		if err != nil {
			t.Fatal(err)
		}
		ss, err := compare.ExtractFCCBSummary(stock)
		if err != nil {
			t.Fatalf("%s stock fccb: %v", f.name, err)
		}
		vs, err := compare.ExtractFCCBSummary(got)
		if err != nil {
			t.Fatalf("%s v2 fccb: %v", f.name, err)
		}
		eq, reasons := compare.CompareFCCBSummary(vs, ss)
		if !eq {
			t.Fatalf("%s fccb mismatch: %v", f.name, reasons)
		}
	}

	// manifest
	sm, err := compare.LoadManifest(filepath.Join("testdata", "mini.stock.ScriptManifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	mbytes, ok := art["ScriptManifest.json"]
	if !ok {
		t.Fatalf("missing manifest")
	}
	tmp := t.TempDir()
	mp := filepath.Join(tmp, "ScriptManifest.json")
	if err := os.WriteFile(mp, mbytes, 0o644); err != nil {
		t.Fatal(err)
	}
	vm2, err := compare.LoadManifest(mp)
	if err != nil {
		t.Fatal(err)
	}
	d := compare.CompareManifest(vm2, sm)
	if !d.Equal {
		t.Fatalf("manifest mismatch: missing=%v extra=%v notes=%v", d.MissingGraphPath, d.ExtraGraphPath, d.Notes)
	}
}

func stockPathID(path string) string {
	prefix := []byte{0xBB, 0xAD, 0x73, 0xE0, 0x5C, 0x3D}
	b := append(append([]byte{}, prefix...), []byte(path)...)
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	out := make([]byte, 0, (len(b)*4/3)+4)
	for i := 0; i < len(b); i += 3 {
		var n uint32
		remain := len(b) - i
		n |= uint32(b[i]) << 16
		if remain > 1 {
			n |= uint32(b[i+1]) << 8
		}
		if remain > 2 {
			n |= uint32(b[i+2])
		}
		out = append(out, alphabet[(n>>18)&63], alphabet[(n>>12)&63])
		if remain > 1 {
			out = append(out, alphabet[(n>>6)&63])
		} else {
			out = append(out, '=')
		}
		if remain > 2 {
			out = append(out, alphabet[n&63])
		} else {
			out = append(out, '=')
		}
	}
	return string(out)
}
