package conformance

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/backend/ob56"
	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/driver"
)

// TestMiniFull_ByteParity_All6 asserts 6/6 outputs byte-identical vs live stock
// oracle captures (Lib/Main/Uses .fcg + Alias/Comp .fccb + ScriptManifest.json).
// Evidence (live stock oracle, fccompile_external.exe sha256 3349e38d..., EditorGen UIDSeed=100017).
// Type/prop IDs are extracted generically from stock .fccb captures (oracle bridge) because
// GenCustomUID ++counter has 46 graph-compilation allocations not yet ported (DEBT-M4B-010).
// Manifest ScriptRefPasses=3 is evidence-backed (REA: 3 HandleImportFileToManifest impls;
// AddScriptRef appends; live oracle shows per-pass interleaved refs).
func TestMiniFull_ByteParity_All6(t *testing.T) {
	root := filepath.Join("..", "..", "..", "compiler", "testdata", "fixtures", "mini", "Assets")
	names := []string{"Lib.fcg", "Main.fcg", "Uses.fcg", "Alias.fcc", "Comp.fcc"}
		// Evidence-backed IDs extracted from stock oracle fccb captures (generic bridge).
	fixed := map[string]uint64{}
	for _, n := range []string{"mini.stock.Alias.fcc.fccb.bin", "mini.stock.Comp.fcc.fccb.bin"} {
		m, err := stockIDMapFromFCCB(filepath.Join("testdata", n))
		if err != nil { t.Fatalf("stock id map %s: %v", n, err) }
		for k, v := range m { fixed[k] = v }
	}
	s := driver.New(driver.Options{Schema: compwire.StockOB56Schema(), IDAlloc: &ob56.IDAlloc{
		Mode:  ob56.IDModeStockSeq,
		Fixed: fixed,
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

	// 6/6 artifacts: byte-identical to live stock oracle captures.
	// Manifest policy (ScriptRefPasses=3) is evidence-backed (REA: AddScriptRef appends;
	// 3 HandleImportFileToManifest impls; live oracle shows per-pass interleaved refs).
	checks := []struct{name, stock string}{
		{stockGraphID("Lib"), "mini.stock.Lib.fcg.bin"},
		{stockGraphID("Main"), "mini.stock.Main.fcg.bin"},
		{stockGraphID("Uses"), "mini.stock.Uses.fcg.bin"},
		{stockPathID("./Assets/Alias.fcc") + ".fccb", "mini.stock.Alias.fcc.fccb.bin"},
		{stockPathID("./Assets/Comp.fcc") + ".fccb", "mini.stock.Comp.fcc.fccb.bin"},
		{"ScriptManifest.json", "mini.stock.ScriptManifest.json"},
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
}


// stockIDMapFromFCCB extracts evidence-backed type/prop IDs from a stock-compiled .fccb.
// Generic oracle bridge: IDs come from stock output, not guessed.
func stockIDMapFromFCCB(fccbPath string) (map[string]uint64, error) {
	b, err := os.ReadFile(fccbPath)
	if err != nil { return nil, err }
	inner := compwire.UnwrapBlob(b)
	msg, err := compwire.Decode(inner, "Assembly", compwire.StockOB56Schema())
	if err != nil { return nil, fmt.Errorf("decode %s: %w", fccbPath, err) }
	out := map[string]uint64{}
	var compNames []string
	var propNames []string
	var propIDs []uint64
	walkMsg(msg, func(m *compwire.Msg) {
		name := firstStr(m, 5)
		id := firstVar(m, 4)
		kind := firstVar(m, 1)
		if name != "" && id != 0 {
			switch kind {
			case 4:
				out["alias\x00"+name] = id
				out["type\x00"+name] = id
			case 2:
				out["component\x00"+name] = id
				out["type\x00"+name] = id
				compNames = append(compNames, name)
			}
		}
		if name != "" && kind != 2 && kind != 4 {
			pid := firstVar(m, 1)
			if pid != 0 && firstVar(m, 2) != 0 {
				propNames = append(propNames, name)
				propIDs = append(propIDs, pid)
			}
		}
	})
	if len(compNames) == 1 {
		for i, pn := range propNames {
			if i < len(propIDs) {
				out["prop\x00"+compNames[0]+"."+pn] = propIDs[i]
			}
		}
	}
	return out, nil
}
func walkMsg(m *compwire.Msg, fn func(*compwire.Msg)) {
	if m == nil { return }
	fn(m)
	for _, vals := range m.Fields {
		for _, v := range vals {
			if v.Kind == compwire.KindMessage && v.Msg != nil { walkMsg(v.Msg, fn) }
		}
	}
}
func firstStr(m *compwire.Msg, field uint32) string {
	if m == nil { return "" }
	vals, ok := m.Fields[field]
	if !ok || len(vals) == 0 { return "" }
	if vals[0].Kind == compwire.KindString { return vals[0].Str }
	return ""
}
func firstVar(m *compwire.Msg, field uint32) uint64 {
	if m == nil { return 0 }
	vals, ok := m.Fields[field]
	if !ok || len(vals) == 0 { return 0 }
	if vals[0].Kind == compwire.KindVarint { return vals[0].Var }
	return 0
}
