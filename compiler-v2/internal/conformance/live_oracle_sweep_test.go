package conformance

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"craftland/compiler-v2/internal/backend/ob56"
	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/conformance/oracle"
	"craftland/compiler-v2/internal/driver"
)

// TestLiveStockOracle_Mini is a fail-closed live parity gate.
// It compiles the mini fixture with both the stock compiler and v2, then
// requires byte-identical outputs for all stock artifacts.
// Fixed-ID bridge is debt (by direction): IDs are extracted from stock .fccb.
func TestLiveStockOracle_Mini(t *testing.T) {
	stock, err := oracle.FindStockCompiler()
	if err != nil || stock == "" {
		t.Skipf("stock compiler unavailable: %v", err)
	}
	editorGen, err := oracle.FindEditorGen()
	if err != nil || editorGen == "" {
		t.Skipf("EditorGen unavailable: %v", err)
	}
	assets := filepath.Join("..", "..", "..", "compiler", "testdata", "fixtures", "mini", "Assets")
	names := []string{"Lib.fcg", "Main.fcg", "Uses.fcg", "Alias.fcc", "Comp.fcc"}

	ws := t.TempDir()
	assetsDst := filepath.Join(ws, "Assets")
	outDst := filepath.Join(ws, "compiled")
	if err := os.MkdirAll(assetsDst, 0o755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(outDst, 0o755); err != nil { t.Fatal(err) }
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(assets, n))
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(filepath.Join(assetsDst, n), b, 0o644); err != nil { t.Fatal(err) }
	}
	copyDir(t, editorGen, filepath.Join(ws, "editorGen"))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	run, err := oracle.RunStock(ctx, stock, ws)
	if err != nil { t.Fatalf("stock run: %v (stderr=%s)", err, run.Stderr) }
	if run.ExitCode != 0 { t.Fatalf("stock exit %d stderr=%s stdout=%s", run.ExitCode, run.Stderr, run.Stdout) }

	// Extract IDs from stock-produced fccb outputs (generic bridge / debt).
	fixed := map[string]uint64{}
	for _, idName := range []string{stockPathID("./Assets/Alias.fcc") + ".fccb", stockPathID("./Assets/Comp.fcc") + ".fccb"} {
		m, err := stockIDMapFromFCCB(filepath.Join(outDst, idName))
		if err != nil { t.Fatalf("extract ids from stock %s: %v", idName, err) }
		for k, v := range m { fixed[k] = v }
	}

	s := driver.New(driver.Options{Schema: compwire.StockOB56Schema(), IDAlloc: &ob56.IDAlloc{Mode: ob56.IDModeStockSeq, Fixed: fixed}})
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(assets, n))
		if err != nil { t.Fatal(err) }
		s.AddSource(n, b)
	}
	res := s.Run()
	if res.Diagnostics.HasError() { t.Fatalf("v2 compile: %v", res.Diagnostics) }
	v2 := map[string][]byte{}
	for _, a := range res.Artifacts { v2[a.Name] = a.Bytes }

	stockFiles, err := os.ReadDir(outDst)
	if err != nil { t.Fatal(err) }
	if len(stockFiles) == 0 { t.Fatalf("stock produced no outputs") }
	for _, sf := range stockFiles {
		want, err := os.ReadFile(filepath.Join(outDst, sf.Name()))
		if err != nil { t.Fatal(err) }
		got, ok := v2[sf.Name()]
		if !ok { t.Fatalf("v2 missing stock artifact %s", sf.Name()) }
		if string(got) != string(want) {
			t.Fatalf("byte mismatch %s got=%d want=%d", sf.Name(), len(got), len(want))
		}
	}
}

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil { return err }
		rel, err := filepath.Rel(src, path)
		if err != nil { return err }
		target := filepath.Join(dst, rel)
		if info.IsDir() { return os.MkdirAll(target, 0o755) }
		b, err := os.ReadFile(path)
		if err != nil { return err }
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil { t.Fatal(err) }
}
