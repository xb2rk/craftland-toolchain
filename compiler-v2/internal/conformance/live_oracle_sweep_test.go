package conformance

import (
	"strings"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"craftland/compiler-v2/internal/backend/ob56"
	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/conformance/oracle"
	"craftland/compiler-v2/internal/driver"
	"craftland/compiler-v2/internal/moduleindex"
)

type sweepCase struct {
	name       string
	assetsRel  string // relative to compiler/testdata/fixtures
	sourceExts []string
	// Debt: v1-proven/stock-observed type IDs for builtin/func types not yet bound.
	builtinTypeIDs     map[string]uint64
	resolveStorageType map[string]uint64
}

// Supported live-oracle parity fixtures (fail-closed). Extend as v2 coverage lands.
// Fixed-ID bridge is debt (by direction): IDs are extracted from stock .fccb.
var liveSweepCases = []sweepCase{
	{name: "mini", assetsRel: filepath.Join("mini", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "enums", assetsRel: filepath.Join("enums", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	// DEBT (F-M4B-003-symbols-fixedid-debt, pay later): symbols blocked from live sweep.
	// Manifest matches (215/215). Graph 522/522 but func GetOp f9 is GenCustomUID seq-allocated
	// (non-stable across stock runs: observed 100753/100484). Not a bind/emit logic gap.
	// Lift by porting v1 allocator/type-table/module-binding order, then add to sweep as byte-identical.
}

func TestLiveStockOracle_SupportedFixtures(t *testing.T) {
	stock, err := oracle.FindStockCompiler()
	if err != nil || stock == "" {
		t.Skipf("stock compiler unavailable: %v", err)
	}
	editorGen, err := oracle.FindEditorGen()
	if err != nil || editorGen == "" {
		t.Skipf("EditorGen unavailable: %v", err)
	}
	for _, tc := range liveSweepCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			runLiveParityCase(t, stock, editorGen, tc)
		})
	}
}

func runLiveParityCase(t *testing.T, stock, editorGen string, tc sweepCase) {
	t.Helper()
	assets := filepath.Join("..", "..", "..", "compiler", "testdata", "fixtures", tc.assetsRel)
	entries, err := os.ReadDir(assets)
	if err != nil { t.Fatal(err) }
	var names []string
	for _, e := range entries {
		if e.IsDir() { continue }
		for _, ext := range tc.sourceExts {
			if filepath.Ext(e.Name()) == ext { names = append(names, e.Name()); break }
		}
	}
	if len(names) == 0 { t.Fatalf("no sources in %s", assets) }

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
	stockFiles, err := os.ReadDir(outDst)
	if err != nil { t.Fatal(err) }
	for _, sf := range stockFiles {
		if filepath.Ext(sf.Name()) != ".fccb" { continue }
		m, err := stockIDMapFromFCCB(filepath.Join(outDst, sf.Name()))
		if err != nil { t.Fatalf("extract ids from stock %s: %v", sf.Name(), err) }
		for k, v := range m { fixed[k] = v }
	}

	ix := moduleindex.New()
	_ = ix.LoadProfilesJSON(filepath.Join("..", "..", "..", "compiler", "internal", "dialect", "profiles.json"))
	ix.ApplyOB56EnumManifestKinds()
	opts := driver.Options{Schema: compwire.StockOB56Schema(), IDAlloc: &ob56.IDAlloc{Mode: ob56.IDModeStockSeq, Fixed: fixed}, ModuleIndex: ix}
	if len(tc.builtinTypeIDs) > 0 {
		m := tc.builtinTypeIDs
		opts.BuiltinResultTypeID = func(name string) (uint64, bool) { v, ok := m[name]; return v, ok }
	}
	if len(tc.resolveStorageType) > 0 {
		m := tc.resolveStorageType
		opts.ResolveStorageType = func(name string) (uint64, bool) {
			if v, ok := m[name]; ok { return v, ok }
			if strings.Contains(name, "func(") {
				if v, ok := m["func(value int) int"]; ok { return v, ok }
			}
			return 0, false
		}
	}
	s := driver.New(opts)
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(assets, n))
		if err != nil { t.Fatal(err) }
		s.AddSource(n, b)
	}
	res := s.Run()
	if res.Diagnostics.HasError() { t.Fatalf("v2 compile: %v", res.Diagnostics) }
	v2 := map[string][]byte{}
	for _, a := range res.Artifacts { v2[a.Name] = a.Bytes }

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
