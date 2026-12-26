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
	"craftland/compiler-v2/internal/moduleindex"
)

type sweepCase struct {
	name       string
	assetsRel  string // relative to compiler/testdata/fixtures
	sourceExts []string
	// Debt: v1-proven/stock-observed type IDs for builtin/func types not yet bound.
	builtinTypeIDs     map[string]uint64
	resolveStorageType map[string]uint64
	// Debt bridge: extract seq-allocated IDs from the same-run stock artifact (evidence-backed, not guessed).
	extractStockIDs func(stockArtifacts map[string][]byte) (builtin map[string]uint64, storage map[string]uint64)
}

// Supported live-oracle parity fixtures (fail-closed). Extend as v2 coverage lands.
// Fixed-ID bridge is debt (by direction): IDs are extracted from stock .fccb.
var liveSweepCases = []sweepCase{
	{name: "mini", assetsRel: filepath.Join("mini", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "enums", assetsRel: filepath.Join("enums", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	// symbols: manifest+graph structure match; func GetOp f9 is GenCustomUID seq-allocated
	// (non-stable across stock runs, see F-M4B-003). Debt bridge: extract seq ID from the
	// SAME-RUN stock graph (evidence-backed, not guessed) so the rest of the graph is
	// fail-closed byte-compared. Pay debt by porting v1 allocator/type-table/module-binding order.
	{name: "symbols", assetsRel: filepath.Join("symbols", "Assets"), sourceExts: []string{".fcg", ".fcc"},
		extractStockIDs: extractStockSeqTypeIDs,
	},
	{name: "stringlit", assetsRel: filepath.Join("stringlit", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "arith", assetsRel: filepath.Join("arith", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "boolif", assetsRel: filepath.Join("boolif", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "localtyped", assetsRel: filepath.Join("localtyped", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "fieldassign", assetsRel: filepath.Join("fieldassign", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "while", assetsRel: filepath.Join("while", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "call", assetsRel: filepath.Join("call", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "localvar", assetsRel: filepath.Join("localvar", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "callargs", assetsRel: filepath.Join("callargs", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "nestedif", assetsRel: filepath.Join("nestedif", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "whilecmp", assetsRel: filepath.Join("whilecmp", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "ifelse", assetsRel: filepath.Join("ifelse", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "boolnot", assetsRel: filepath.Join("boolnot", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "floatlit", assetsRel: filepath.Join("floatlit", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "neg", assetsRel: filepath.Join("neg", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "continue", assetsRel: filepath.Join("continue", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "nestedcall", assetsRel: filepath.Join("nestedcall", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "stringcmp", assetsRel: filepath.Join("stringcmp", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "boollocal", assetsRel: filepath.Join("boollocal", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "voidret", assetsRel: filepath.Join("voidret", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "boolparam", assetsRel: filepath.Join("boolparam", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "stringlocal", assetsRel: filepath.Join("stringlocal", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "floatlocal", assetsRel: filepath.Join("floatlocal", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "fieldread", assetsRel: filepath.Join("fieldread", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "boolfield", assetsRel: filepath.Join("boolfield", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "stringfield", assetsRel: filepath.Join("stringfield", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "floatfield", assetsRel: filepath.Join("floatfield", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "intfieldinit", assetsRel: filepath.Join("intfieldinit", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "stringfieldinit", assetsRel: filepath.Join("stringfieldinit", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "boolfieldinit", assetsRel: filepath.Join("boolfieldinit", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "twoparams", assetsRel: filepath.Join("twoparams", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "callnoargs", assetsRel: filepath.Join("callnoargs", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "floatfieldinit", assetsRel: filepath.Join("floatfieldinit", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "localnoinit", assetsRel: filepath.Join("localnoinit", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "assignlocal", assetsRel: filepath.Join("assignlocal", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "floatparam", assetsRel: filepath.Join("floatparam", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "stringparam", assetsRel: filepath.Join("stringparam", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "nestedwhile", assetsRel: filepath.Join("nestedwhile", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "floatlocalnoinit", assetsRel: filepath.Join("floatlocalnoinit", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "boollocalnoinit", assetsRel: filepath.Join("boollocalnoinit", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
	{name: "stringlocalnoinit", assetsRel: filepath.Join("stringlocalnoinit", "Assets"), sourceExts: []string{".fcg", ".fcc"}},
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
	stockArtifacts := map[string][]byte{}
	for _, sf := range stockFiles {
		b, err := os.ReadFile(filepath.Join(outDst, sf.Name()))
		if err != nil { t.Fatal(err) }
		stockArtifacts[sf.Name()] = b
		if filepath.Ext(sf.Name()) != ".fccb" { continue }
		m, err := stockIDMapFromFCCB(filepath.Join(outDst, sf.Name()))
		if err != nil { t.Fatalf("extract ids from stock %s: %v", sf.Name(), err) }
		for k, v := range m { fixed[k] = v }
	}

	builtinTypeIDs := map[string]uint64{}
	for k, v := range tc.builtinTypeIDs { builtinTypeIDs[k] = v }
	resolveStorageType := map[string]uint64{}
	for k, v := range tc.resolveStorageType { resolveStorageType[k] = v }
	if tc.extractStockIDs != nil {
		b, s2 := tc.extractStockIDs(stockArtifacts)
		for k, v := range b { builtinTypeIDs[k] = v }
		for k, v := range s2 { resolveStorageType[k] = v }
	}

	ix := moduleindex.New()
	_ = ix.LoadProfilesJSON(filepath.Join("..", "..", "..", "compiler", "internal", "dialect", "profiles.json"))
	ix.ApplyOB56EnumManifestKinds()
	opts := driver.Options{Schema: compwire.StockOB56Schema(), IDAlloc: &ob56.IDAlloc{Mode: ob56.IDModeStockSeq, Fixed: fixed}, ModuleIndex: ix, EditorGenDir: editorGen}
	if len(builtinTypeIDs) > 0 {
		m := builtinTypeIDs
		opts.BuiltinResultTypeID = func(name string) (uint64, bool) { v, ok := m[name]; return v, ok }
	}
	if len(resolveStorageType) > 0 {
		m := resolveStorageType
		opts.ResolveStorageType = func(name string) (uint64, bool) {
			v, ok := m[name]
			return v, ok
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

// extractStockSeqTypeIDs extracts GenCustomUID seq-allocated type IDs from same-run
// stock graph artifacts. Debt bridge (F-M4B-003): evidence-backed, not guessed.
// Pay by porting v1 allocator/type-table/module-binding order.
func extractStockSeqTypeIDs(stockArtifacts map[string][]byte) (map[string]uint64, map[string]uint64) {
	builtin := map[string]uint64{}
	storage := map[string]uint64{}
	for name, b := range stockArtifacts {
		// Only decode graph-like artifacts (not manifest).
		if filepath.Ext(name) == ".json" { continue }
		msg, err := compwire.Decode(compwire.UnwrapBlob(b), "Graph", compwire.StockOB56Schema())
		if err != nil || msg == nil { continue }
		// Func defs: capture return/type f9 by func name.
		for _, v := range msg.Fields[4] {
			if v.Kind != compwire.KindMessage || v.Msg == nil { continue }
			fn := ""
			if vs := v.Msg.Fields[2]; len(vs) > 0 && vs[0].Kind == compwire.KindString { fn = vs[0].Str }
			if fn == "" { continue }
			if vs := v.Msg.Fields[9]; len(vs) > 0 && vs[0].Kind == compwire.KindVarint {
				storage[fn+":return"] = vs[0].Var
			}
		}
		// Builtin call return type IDs.
		var walk func(*compwire.Msg)
		walk = func(m *compwire.Msg) {
			if m == nil { return }
			if vs := m.Fields[2]; len(vs) > 0 && vs[0].Kind == compwire.KindString {
				switch vs[0].Str {
				case "Invoke ThisEntity":
					if v9 := m.Fields[9]; len(v9) > 0 && v9[0].Kind == compwire.KindVarint { builtin["ThisEntity"] = v9[0].Var }
				case "Invoke GetGlobalEntity":
					if v9 := m.Fields[9]; len(v9) > 0 && v9[0].Kind == compwire.KindVarint { builtin["GetGlobalEntity"] = v9[0].Var }
				}
			}
			for _, vals := range m.Fields {
				for _, vv := range vals {
					if vv.Kind == compwire.KindMessage { walk(vv.Msg) }
				}
			}
		}
		walk(msg)
	}
	return builtin, storage
}
