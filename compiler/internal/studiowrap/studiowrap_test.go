package studiowrap

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

// --- fakes ---------------------------------------------------------

type fakeStock struct {
	calls int
	code  int
	write func(outDir string)
}

func (f *fakeStock) Run(exe string, args []string, dir string, stdout, stderr io.Writer) int {
	f.calls++
	if f.write != nil {
		out := ""
		for i, a := range args {
			if a == "-o" && i+1 < len(args) {
				out = args[i+1]
			}
		}
		if out != "" {
			f.write(out)
		}
	}
	return f.code
}

const libSrc = `func ListenIt(ev EventID)
func SetIt(p PropID) int
`

const mainSrc = `import "Lib.fcc" as Lib

static graph Main {
  Count int = 0

  func Bump() int {
    Count += 1
    return Count
  }
}
`

func fakeMirror() *toolchain.Mirror {
	types := map[string]dialect.ID{}
	for _, pin := range dialect.Pins() {
		types[pin.Name] = dialect.IDFromUint64(pin.ID)
	}
	return &toolchain.Mirror{
		TypesByName: types,
		APIsByFile: map[string]map[string]dialect.ID{
			"Lib.fcc": {"ListenIt": 777001, "SetIt": 777002},
		},
		ComponentsByFile: map[string]map[string]toolchain.MirrorComponent{},
	}
}

func fakeInputs(files []source.File) backend.PreparedInputs {
	ed := &toolchain.EditorSnapshot{Prefix: []byte("FC"), Contract: toolchain.DefaultEditorContract()}
	gen := toolchain.NewGenerationFull("test", fakeMirror(),
		[]source.File{{Path: "Lib.fcc", Bytes: []byte(libSrc)}}, nil, "", ed)
	return backend.PreparedInputs{
		ProjectID:     "test",
		Generation:    gen,
		Files:         files,
		SourcesDigest: source.DigestFiles(files),
		SourceCount:   len(files),
	}
}

// testEnv lays out a temp project + fake stock exe + config file,
// returning the pieces a Run call needs.
type testEnv struct {
	root     string // project root (cwd)
	ownExe   string
	stockExe string
	outDir   string
	egenDir  string
	files    []source.File
}

func newTestEnv(t *testing.T, configJSON string, files []source.File) testEnv {
	t.Helper()
	root := t.TempDir()
	proj := filepath.Join(root, "Proj")
	egen := filepath.Join(root, "editorGen")
	out := filepath.Join(root, "out")
	for _, d := range []string{filepath.Join(proj, "Assets"), egen, out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(egen, "EditorGenSymbol.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	stockExe := filepath.Join(root, "fake-stock.exe")
	if err := os.WriteFile(stockExe, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	ownExe := filepath.Join(root, "fcwrap.exe")
	if err := os.WriteFile(ownExe, []byte("wrap"), 0o755); err != nil {
		t.Fatal(err)
	}
	if configJSON != "" {
		// JSON strings need forward slashes on Windows.
		slash := func(p string) string { return strings.ReplaceAll(p, "\\", "/") }
		cfg := strings.ReplaceAll(configJSON, "__STOCK__", slash(stockExe))
		cfg = strings.ReplaceAll(cfg, "__CACHE__", slash(filepath.Join(root, "cache")))
		cfg = strings.ReplaceAll(cfg, "__TELEMETRY__", slash(filepath.Join(root, "telemetry.jsonl")))
		if err := os.WriteFile(filepath.Join(proj, ".fcwrap.json"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if files == nil {
		files = []source.File{{Path: "Assets/Main.fcg", Bytes: []byte(mainSrc)}}
	}
	return testEnv{root: proj, ownExe: ownExe, stockExe: stockExe, outDir: out, egenDir: egen, files: files}
}

func (e testEnv) stockArgs() []string {
	return []string{
		"-i", filepath.Join(e.root, "Assets"),
		"-o", e.outDir,
		"-e", e.egenDir,
		"-s", filepath.Join(e.egenDir, "EditorGenSymbol.json"),
		"-g",
	}
}

func testHooks(stock *fakeStock, files []source.File) Hooks {
	b := backend.New()
	return Hooks{
		Stock: stock,
		LoadInputs: func(backend.LoadOptions) (backend.PreparedInputs, error) {
			return fakeInputs(files), nil
		},
		Compile: b.Compile,
	}
}

func telemetryEvents(t *testing.T, path string) []telemetryEvent {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read telemetry: %v", err)
	}
	var out []telemetryEvent
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var ev telemetryEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("telemetry line: %v (%s)", err, line)
		}
		out = append(out, ev)
	}
	return out
}

func runWrap(e testEnv, stock *fakeStock, args []string) (int, *bytes.Buffer) {
	var stderr bytes.Buffer
	code := run(args, e.ownExe, e.root, io.Discard, &stderr, testHooks(stock, e.files))
	return code, &stderr
}

// --- routing tests -------------------------------------------------

func TestDelegateFlagsGoToStock(t *testing.T) {
	for _, flag := range []string{"-k", "-m", "-agent"} {
		e := newTestEnv(t, `{"mode":"editor","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
		stock := &fakeStock{code: 7}
		args := append(e.stockArgs(), flag)
		if flag == "-agent" {
			args = append(args, "x")
		}
		code, _ := runWrap(e, stock, args)
		if code != 7 || stock.calls != 1 {
			t.Fatalf("%s: code=%d stockCalls=%d, want stock passthrough exit 7", flag, code, stock.calls)
		}
	}
}

// TestPublishKindServedByServeMode: serve answers
// publish/build-labeled invocations too. The label comes
// from the app.asar publish-route patch and also fires for
// editor/GameView compiles sharing the Export pipeline, so
// it must never route serve back to stock.
func TestPublishKindServedByServeMode(t *testing.T) {
	t.Setenv("FCC_BUILD_KIND", "publish")
	e := newTestEnv(t, `{"mode":"serve","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
	stock := &fakeStock{}
	code, stderr := runWrap(e, stock, e.stockArgs())
	if code != 0 || stock.calls != 0 {
		t.Fatalf("publish+serve: code=%d stock=%d stderr=%s, want ours to serve", code, stock.calls, stderr.String())
	}
	entries, _ := os.ReadDir(e.outDir)
	if len(entries) == 0 {
		t.Fatal("publish+serve produced no output")
	}
	evs := telemetryEvents(t, filepath.Join(e.root, "..", "telemetry.jsonl"))
	if len(evs) != 1 || evs[0].Status != "ok" || evs[0].Kind != "publish" || evs[0].Mode != "serve" {
		t.Fatalf("telemetry = %+v, want one ok publish/serve event", evs)
	}
}

// TestDangerousModeAliasesToServe: a legacy
// "mode":"dangerous" config canonicalizes to serve and
// serves publish with no env unlock and no allowlist. A
// slot-local fcwrap.json carrying the retired
// dangerousEnabled field must be tolerated by the strict
// config decoder, never required.
func TestDangerousModeAliasesToServe(t *testing.T) {
	t.Setenv("FCC_BUILD_KIND", "publish")
	e := newTestEnv(t, `{"mode":"dangerous","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
	slotCfg := filepath.Join(e.root, "..", "fcwrap.json")
	if err := os.WriteFile(slotCfg, []byte(`{"dangerousEnabled":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	stock := &fakeStock{}
	code, stderr := runWrap(e, stock, e.stockArgs())
	if code != 0 || stock.calls != 0 {
		t.Fatalf("dangerous-as-serve publish: code=%d stock=%d stderr=%s, want ours to serve", code, stock.calls, stderr.String())
	}
	entries, _ := os.ReadDir(e.outDir)
	if len(entries) == 0 {
		t.Fatal("dangerous-as-serve publish produced no output")
	}
	evs := telemetryEvents(t, filepath.Join(e.root, "..", "telemetry.jsonl"))
	if len(evs) != 1 || evs[0].Status != "ok" || evs[0].Mode != "serve" {
		t.Fatalf("telemetry = %+v, want one ok serve event (dangerous canonicalized)", evs)
	}
}

func TestEditorModeCompilesAndPublishes(t *testing.T) {
	e := newTestEnv(t, `{"mode":"editor","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
	stock := &fakeStock{}
	code, stderr := runWrap(e, stock, e.stockArgs())
	if code != 0 {
		t.Fatalf("editor compile exit=%d stderr=%s", code, stderr.String())
	}
	if stock.calls != 0 {
		t.Fatalf("stock called %d times in editor success path", stock.calls)
	}
	entries, err := os.ReadDir(e.outDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("editor output missing: %v (%d entries)", err, len(entries))
	}
	evs := telemetryEvents(t, filepath.Join(e.root, "..", "telemetry.jsonl"))
	if len(evs) != 1 || evs[0].Status != "ok" {
		t.Fatalf("telemetry = %+v, want one ok event", evs)
	}
}

func TestEditorFailureFallsBackToStock(t *testing.T) {
	bad := []source.File{{Path: "Assets/Bad.fcg", Bytes: []byte("static graph Bad { func Broken( }")}}
	e := newTestEnv(t, `{"mode":"editor","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, bad)
	stock := &fakeStock{code: 0}
	code, _ := runWrap(e, stock, e.stockArgs())
	if code != 0 || stock.calls != 1 {
		t.Fatalf("fallback: code=%d stock=%d, want stock rescue", code, stock.calls)
	}
}

func TestShadowModeEqualAndDiff(t *testing.T) {
	// Precompute our bundle so fake stock can emit byte-identical tree.
	e0 := newTestEnv(t, "", nil)
	vb, err := backend.New().Compile(fakeInputs(e0.files), backend.CompileOptions{Mode: 0, Manifest: true})
	if err != nil {
		t.Fatal(err)
	}
	e := newTestEnv(t, `{"mode":"shadow","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
	stock := &fakeStock{write: func(outDir string) {
		for name, data := range vb.Files {
			_ = os.WriteFile(filepath.Join(outDir, name), data, 0o644)
		}
	}}
	code, _ := runWrap(e, stock, e.stockArgs())
	if code != 0 || stock.calls != 1 {
		t.Fatalf("shadow equal: code=%d stock=%d", code, stock.calls)
	}
	evs := telemetryEvents(t, filepath.Join(e.root, "..", "telemetry.jsonl"))
	if len(evs) != 1 || evs[0].Shadow != "equal" {
		t.Fatalf("shadow equal telemetry = %+v", evs)
	}

	// Diff: stock writes garbage instead.
	stock2 := &fakeStock{write: func(outDir string) {
		_ = os.WriteFile(filepath.Join(outDir, "whatever.blob"), []byte("x"), 0o644)
	}}
	code, _ = runWrap(e, stock2, e.stockArgs())
	if code != 0 {
		t.Fatalf("shadow diff exit=%d, want 0 (stock outcome preserved)", code)
	}
	evs = telemetryEvents(t, filepath.Join(e.root, "..", "telemetry.jsonl"))
	last := evs[len(evs)-1]
	if last.Shadow != "diff" || last.Diffs == 0 {
		t.Fatalf("shadow diff telemetry = %+v", last)
	}
}

func TestPublishServeFailureFallsBackToStock(t *testing.T) {
	// Serve answering publish is safe only because any
	// compile failure falls back to stock (runEditor).
	t.Setenv("FCC_BUILD_KIND", "publish")
	bad := []source.File{{Path: "Assets/Bad.fcg", Bytes: []byte("static graph Bad { func Broken( }")}}
	e := newTestEnv(t, `{"mode":"serve","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, bad)
	stock := &fakeStock{code: 0}
	code, _ := runWrap(e, stock, e.stockArgs())
	if code != 0 || stock.calls != 1 {
		t.Fatalf("publish failure fallback: code=%d stock=%d, want stock rescue", code, stock.calls)
	}
}

func TestMalformedConfigForcesOff(t *testing.T) {
	e := newTestEnv(t, `{"mode":`, nil)
	// Malformed config yields no stockExe; point discovery at
	// the fake exe explicitly so the test does not depend on a
	// stock install existing on the host (CI has none).
	t.Setenv("FC_WRAP_STOCK_EXE", e.stockExe)
	stock := &fakeStock{code: 3}
	code, _ := runWrap(e, stock, e.stockArgs())
	if code != 3 || stock.calls != 1 {
		t.Fatalf("malformed config: code=%d stock=%d, want stock passthrough", code, stock.calls)
	}
}

func TestUnknownFlagDelegates(t *testing.T) {
	e := newTestEnv(t, `{"mode":"editor","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
	stock := &fakeStock{}
	args := append(e.stockArgs(), "-zzz")
	code, _ := runWrap(e, stock, args)
	if code != 0 || stock.calls != 1 {
		t.Fatalf("unknown flag: code=%d stock=%d, want delegate", code, stock.calls)
	}
}

// --- config unit tests ----------------------------------------------

func TestConfigPrecedence(t *testing.T) {
	root := t.TempDir()
	cfgPath := filepath.Join(root, ".fcwrap.json")
	if err := os.WriteFile(cfgPath, []byte(`{"mode":"editor","workers":2,"cacheEnabled":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _ := resolveConfig(cfgPath, devFlags{})
	if cfg.Mode != "serve" || cfg.Workers != 2 || cfg.CacheEnabled {
		t.Fatalf("file layer: %+v", cfg)
	}
	cfg, _ = resolveConfig(cfgPath, devFlags{mode: "off", workers: 7})
	if cfg.Mode != "off" || cfg.Workers != 7 {
		t.Fatalf("dev-flag layer must win: %+v", cfg)
	}
	cfg, _ = resolveConfig("", devFlags{})
	if cfg.Mode != DefaultMode || !cfg.CacheEnabled {
		t.Fatalf("defaults: %+v", cfg)
	}
	t.Setenv("FC_WRAP_ROLLBACK", "1")
	cfg, warn := resolveConfig(cfgPath, devFlags{mode: "editor"})
	if cfg.Mode != ModeOff || warn != "rollback-env" {
		t.Fatalf("rollback must force off: %+v warn=%q", cfg, warn)
	}
}

// TestResolveRoute pins the pure kind×mode routing decision:
// serve (and the editor/dangerous aliases) answer every
// build kind — the FCC_BUILD_KIND label also fires for
// editor/GameView compiles, so it never routes serve back
// to stock; off/shadow keep publish/build stock-owned.
func TestResolveRoute(t *testing.T) {
	editor := Config{Mode: ModeEditor}
	serve := Config{Mode: ModeServe}
	off := Config{Mode: ModeOff}
	shadow := Config{Mode: ModeShadow}
	dangerous := Config{Mode: ModeDangerous}
	cases := []struct {
		name       string
		kind       string
		cfg        Config
		wantReason string
	}{
		{"publish editor mode", "publish", editor, ""},
		{"build editor mode", "build", editor, ""},
		{"publish serve mode", "publish", serve, ""},
		{"build serve mode", "build", serve, ""},
		{"publish dangerous alias", "publish", dangerous, ""},
		{"build dangerous alias", "build", dangerous, ""},
		{"publish off mode", "publish", off, "publish-direct"},
		{"publish shadow mode", "publish", shadow, "publish-direct"},
		{"preview editor mode", "preview", editor, ""},
		{"empty kind editor mode", "", editor, ""},
		{"preview dangerous alias", "preview", dangerous, ""},
		{"editor kind dangerous alias", "editor", dangerous, ""},
		{"unknown kind", "frobnicate", editor, "unsupported-build-kind:frobnicate"},
		{"kind case folding", "Publish", serve, ""},
	}
	for _, tc := range cases {
		got := resolveRoute(tc.kind, tc.cfg)
		if got.stockReason != tc.wantReason {
			t.Errorf("%s: resolveRoute(%q, mode=%s) = %+v, want reason=%q",
				tc.name, tc.kind, tc.cfg.Mode, got, tc.wantReason)
		}
	}
	if r := modeStockReason(ModeOff); r != "mode-off" {
		t.Errorf("modeStockReason(off) = %q", r)
	}
	if r := modeStockReason(ModeServe); r != "" {
		t.Errorf("modeStockReason(serve) = %q, want serving", r)
	}
	if r := modeStockReason(ModeShadow); r != "" {
		t.Errorf("modeStockReason(shadow) = %q, want serving", r)
	}
	if r := modeStockReason("bogus"); r != "unsupported-mode:bogus" {
		t.Errorf("modeStockReason(bogus) = %q", r)
	}
}

// TestResolveStockExePrefersRealSibling: in a Studio slot
// install the stock binary sits beside the wrapper as
// *.real.exe (crafttool backup) — discovery must find it
// before falling back to config/env/release-dir paths, and an
// explicit config stockExe still wins over the sibling.
func TestResolveStockExePrefersRealSibling(t *testing.T) {
	dir := t.TempDir()
	own := filepath.Join(dir, "fccompile.exe")
	real := filepath.Join(dir, "fccompile_external.real.exe")
	if err := os.WriteFile(real, []byte("stock-real"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FC_WRAP_STOCK_EXE", "")
	if got := resolveStockExe(Config{}, own); got != real {
		t.Fatalf("resolveStockExe = %q, want .real sibling %q", got, real)
	}
	explicit := filepath.Join(dir, "explicit-stock.exe")
	if err := os.WriteFile(explicit, []byte("explicit"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveStockExe(Config{StockExe: explicit}, own); got != explicit {
		t.Fatalf("resolveStockExe(config) = %q, want explicit %q", got, explicit)
	}
	// The wrapper's own path is never a candidate (self-delegation loop).
	if got := resolveStockExe(Config{StockExe: own}, own); got == own {
		t.Fatal("resolveStockExe returned ownExe (self-delegation)")
	}
}

func TestProjectLockStealsStale(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, lockNameForPath(filepath.Join(dir, "Proj")))
	lock, err := acquireProjectLock(path, time.Second, 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	// Age the lock beyond timeout: next acquire steals it.
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	lock2, err := acquireProjectLock(path, time.Second, 10*time.Millisecond)
	if err != nil {
		t.Fatalf("stale steal: %v", err)
	}
	lock.Release()
	lock2.Release()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("lock file remains after release: %v", err)
	}
}
