package studiowrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/contract"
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

// fakeSymbolDoc is a minimal valid EditorGenSymbol.json: the
// fake generation parses it so editor-tier verify compares
// like with like in husk tests.
const fakeSymbolDoc = `{"NameSpace":{"Name":"QUJD","UIDSeed":7},"FileSpaces":[
	{"Path":"Lib.fcc","Symbol":{"Enums":[
		{"ID":100258,"Name":"EResA","Items":[{"Name":"X","Value":"x"}]}
	]}}]}`

const fakeSymbolDocDrifted = `{"NameSpace":{"Name":"QUJD","UIDSeed":7},"FileSpaces":[
	{"Path":"Lib.fcc","Symbol":{"Enums":[
		{"ID":100258,"Name":"EResA","Items":[{"Name":"X","Value":"y"}]}
	]}}]}`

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

func fakeGenFromDoc(doc string) *toolchain.Generation {
	snap, err := toolchain.ParseEditorSnapshot([]byte(doc), toolchain.DefaultEditorContract())
	if err != nil {
		panic("fake symbol doc must parse: " + err.Error())
	}
	stable, _, err := toolchain.EditorFingerprintParts([]byte(doc))
	if err != nil {
		panic("fake symbol fingerprint: " + err.Error())
	}
	return toolchain.NewGenerationFull("test", fakeMirror(),
		[]source.File{{Path: "Lib.fcc", Bytes: []byte(libSrc)}}, nil, stable, snap)
}

func fakeInputs(files []source.File) backend.PreparedInputs {
	return backend.PreparedInputs{
		ProjectID:     "test",
		Generation:    fakeGenFromDoc(fakeSymbolDoc),
		Files:         files,
		SourcesDigest: source.DigestFiles(files),
		SourceCount:   len(files),
	}
}

func fakeInputsFromDoc(doc string, files []source.File) backend.PreparedInputs {
	in := fakeInputs(files)
	in.Generation = fakeGenFromDoc(doc)
	return in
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
	if err := os.WriteFile(filepath.Join(egen, "EditorGenSymbol.json"), []byte(fakeSymbolDoc), 0o644); err != nil {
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

func TestPublishKindStockUnderServe(t *testing.T) {
	// Serve/editor own the editor/debug flows only; publish
	// stays stock-owned unless dangerous is unlocked (see
	// TestDangerousPublishViaSlotConsent).
	t.Setenv("FCC_BUILD_KIND", "publish")
	e := newTestEnv(t, `{"mode":"serve","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
	stock := &fakeStock{}
	code, _ := runWrap(e, stock, e.stockArgs())
	if code != 0 || stock.calls != 1 {
		t.Fatalf("publish+serve: code=%d stock=%d, want stock-direct", code, stock.calls)
	}
	entries, _ := os.ReadDir(e.outDir)
	if len(entries) != 0 {
		t.Fatalf("publish+serve wrote %d files via our compiler, want none", len(entries))
	}
}

// TestDangerousPublishViaSlotConsent: the publish-experiment
// unlock without any environment variable — intent lives in
// the project config (mode dangerous + allowlist), machine
// consent lives in the slot-local fcwrap.json beside the
// wrapper binary ("dangerousEnabled":true), which Studio
// desktop launches cannot supply via env.
func TestDangerousPublishViaSlotConsent(t *testing.T) {
	t.Setenv("FCC_BUILD_KIND", "publish")
	e := newTestEnv(t, `{"mode":"dangerous","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__","allowlist":["Proj"]}`, nil)
	// No slot consent yet: dangerous stays locked, stock answers.
	stock := &fakeStock{}
	if code, _ := runWrap(e, stock, e.stockArgs()); code != 0 || stock.calls != 1 {
		t.Fatalf("dangerous without slot consent: code=%d stock=%d, want stock", code, stock.calls)
	}
	// Grant consent in the slot-local file (exeDir of ownExe).
	slotCfg := filepath.Join(e.root, "..", "fcwrap.json")
	if err := os.WriteFile(slotCfg, []byte(`{"dangerousEnabled":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	stock2 := &fakeStock{}
	code, stderr := runWrap(e, stock2, e.stockArgs())
	if code != 0 || stock2.calls != 0 {
		t.Fatalf("dangerous with slot consent: code=%d stock=%d stderr=%s, want ours to serve publish", code, stock2.calls, stderr.String())
	}
	entries, _ := os.ReadDir(e.outDir)
	if len(entries) == 0 {
		t.Fatal("dangerous publish via slot consent produced no output")
	}
	evs := telemetryEvents(t, filepath.Join(e.root, "..", "telemetry.jsonl"))
	last := evs[len(evs)-1]
	if !last.Dangerous || last.Status != "ok" || last.Kind != "publish" {
		t.Fatalf("telemetry last = %+v, want dangerous ok publish event", last)
	}
}

// TestDangerousViaSlotFileOnly: the reduced desktop setup —
// no project .fcwrap.json at all. The slot fcwrap.json is
// both the located config file (mode+allowlist) and the
// consent carrier (dangerousEnabled), so enabling dangerous
// publish experiments is editing that one machine-local file.
func TestDangerousViaSlotFileOnly(t *testing.T) {
	t.Setenv("FCC_BUILD_KIND", "publish")
	e := newTestEnv(t, "", nil)
	slotCfg := filepath.Join(e.root, "..", "fcwrap.json")
	slash := func(p string) string { return strings.ReplaceAll(p, "\\", "/") }
	content := `{"mode":"dangerous","stockExe":"` + slash(e.stockExe) + `","cacheRoot":"` + slash(filepath.Join(e.root, "..", "cache")) + `","telemetryPath":"` + slash(filepath.Join(e.root, "..", "telemetry.jsonl")) + `","allowlist":["Proj"],"dangerousEnabled":true}`
	if err := os.WriteFile(slotCfg, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	stock := &fakeStock{}
	code, stderr := runWrap(e, stock, e.stockArgs())
	if code != 0 || stock.calls != 0 {
		t.Fatalf("slot-file-only dangerous: code=%d stock=%d stderr=%s, want ours to serve publish", code, stock.calls, stderr.String())
	}
	evs := telemetryEvents(t, filepath.Join(e.root, "..", "telemetry.jsonl"))
	last := evs[len(evs)-1]
	if !last.Dangerous || last.Status != "ok" || last.Kind != "publish" {
		t.Fatalf("telemetry last = %+v, want dangerous ok publish event", last)
	}
}

func TestSlotDangerousConsent(t *testing.T) {
	dir := t.TempDir()
	if slotDangerousConsent(dir) {
		t.Fatal("missing slot config must not consent")
	}
	p := filepath.Join(dir, "fcwrap.json")
	if err := os.WriteFile(p, []byte(`{"dangerousEnabled":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if slotDangerousConsent(dir) {
		t.Fatal("dangerousEnabled:false must not consent")
	}
	if err := os.WriteFile(p, []byte(`{"dangerousEnabled":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if !slotDangerousConsent(dir) {
		t.Fatal("dangerousEnabled:true in slot config must consent")
	}
	if err := os.WriteFile(p, []byte(`{"dangerousEnabled":`), 0o644); err != nil {
		t.Fatal(err)
	}
	if slotDangerousConsent(dir) {
		t.Fatal("malformed slot config must not consent")
	}
}

func TestEditorModeCompilesAndPublishes(t *testing.T) {
	// Phase 11.2 trace join: purpose/trace env must land in telemetry.
	// Phase 11.5 pairing: editor digest env and the L3 outcome must
	// land alongside them (first cold compile in a fresh cache root
	// is a miss; sources counts the prepared inputs).
	t.Setenv("FCC_COMPILE_PURPOSE", "preview")
	t.Setenv("FCC_TRACE_ID", "trace-123")
	t.Setenv("FCC_EDITORGEN_DIGEST", "d15e57c0ffee")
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
	if evs[0].Purpose != "preview" || evs[0].TraceID != "trace-123" {
		t.Fatalf("telemetry purpose/trace = %q/%q, want preview/trace-123 (env join)", evs[0].Purpose, evs[0].TraceID)
	}
	if evs[0].EditorDigest != "d15e57c0ffee" {
		t.Fatalf("telemetry editorDigest = %q, want FCC_EDITORGEN_DIGEST value (11.5 env join)", evs[0].EditorDigest)
	}
	if evs[0].Cache != "miss" {
		t.Fatalf("telemetry cache = %q, want miss on first cold compile (11.5 L3 outcome)", evs[0].Cache)
	}
	if evs[0].Sources < 1 {
		t.Fatalf("telemetry sources = %d, want >=1 prepared inputs (11.5 changed-inputs proxy)", evs[0].Sources)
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

// TestEditorSnapshotDriftReloadsOnce pins the V1-style
// verify guard: a generation loaded from a superseded
// editor snapshot (regen landed after load) is reloaded
// once and compiles against the fresh snapshot instead of
// serving a torn pairing.
func TestEditorSnapshotDriftReloadsOnce(t *testing.T) {
	e := newTestEnv(t, `{"mode":"editor","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
	// Disk snapshot is the drifted doc; the first load
	// returns the stale generation, the reload reads disk.
	if err := os.WriteFile(filepath.Join(e.egenDir, "EditorGenSymbol.json"), []byte(fakeSymbolDocDrifted), 0o644); err != nil {
		t.Fatal(err)
	}
	stock := &fakeStock{}
	loads := 0
	hooks := testHooks(stock, e.files)
	hooks.LoadInputs = func(backend.LoadOptions) (backend.PreparedInputs, error) {
		loads++
		if loads == 1 {
			return fakeInputsFromDoc(fakeSymbolDoc, e.files), nil
		}
		return fakeInputsFromDoc(fakeSymbolDocDrifted, e.files), nil
	}
	var stderr bytes.Buffer
	code := run(e.stockArgs(), e.ownExe, e.root, io.Discard, &stderr, hooks)
	if code != 0 {
		t.Fatalf("drift-reload exit=%d stderr=%s", code, stderr.String())
	}
	if stock.calls != 0 {
		t.Fatalf("stock called %d times, want 0 (reload recovered)", stock.calls)
	}
	if loads != 2 {
		t.Fatalf("LoadInputs calls = %d, want 2 (initial + reload)", loads)
	}
}

// TestEditorSnapshotPersistentDriftFallsBack pins the
// fail-closed side: snapshot drift that survives the reload
// delegates to stock instead of compiling torn inputs.
func TestEditorSnapshotPersistentDriftFallsBack(t *testing.T) {
	e := newTestEnv(t, `{"mode":"editor","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
	if err := os.WriteFile(filepath.Join(e.egenDir, "EditorGenSymbol.json"), []byte(fakeSymbolDocDrifted), 0o644); err != nil {
		t.Fatal(err)
	}
	stock := &fakeStock{code: 7}
	hooks := testHooks(stock, e.files)
	hooks.LoadInputs = func(backend.LoadOptions) (backend.PreparedInputs, error) {
		return fakeInputsFromDoc(fakeSymbolDoc, e.files), nil
	}
	var stderr bytes.Buffer
	code := run(e.stockArgs(), e.ownExe, e.root, io.Discard, &stderr, hooks)
	if code != 7 || stock.calls != 1 {
		t.Fatalf("persistent drift: code=%d stock=%d, want stock fallback (7,1); stderr=%s", code, stock.calls, stderr.String())
	}
}

const fakeSymbolDocV3 = `{"NameSpace":{"Name":"QUJD","UIDSeed":7},"FileSpaces":[
	{"Path":"Lib.fcc","Symbol":{"Enums":[
		{"ID":100258,"Name":"EResA","Items":[{"Name":"X","Value":"z"}]}
	]}}]}`

// TestEditorSnapshotPostCompileDriftReloads pins the
// pre-publish verify: a regen landing during compile
// (editor storm) discards the torn bundle and recompiles
// against the settled snapshot instead of publishing it.
func TestEditorSnapshotPostCompileDriftReloads(t *testing.T) {
	e := newTestEnv(t, `{"mode":"editor","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
	symPath := filepath.Join(e.egenDir, "EditorGenSymbol.json")
	if err := os.WriteFile(symPath, []byte(fakeSymbolDocDrifted), 0o644); err != nil {
		t.Fatal(err)
	}
	stock := &fakeStock{}
	hooks := testHooks(stock, e.files)
	docs := []string{fakeSymbolDoc, fakeSymbolDocDrifted, fakeSymbolDocDrifted, fakeSymbolDocV3}
	loads := 0
	hooks.LoadInputs = func(backend.LoadOptions) (backend.PreparedInputs, error) {
		loads++
		doc := docs[min(loads-1, len(docs)-1)]
		return fakeInputsFromDoc(doc, e.files), nil
	}
	compiles := 0
	realCompile := hooks.Compile
	hooks.Compile = func(in backend.PreparedInputs, opts backend.CompileOptions) (backend.VerifiedBundle, error) {
		compiles++
		if compiles == 1 {
			// Regen lands while the first compile runs.
			if err := os.WriteFile(symPath, []byte(fakeSymbolDocV3), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return realCompile(in, opts)
	}
	var stderr bytes.Buffer
	code := run(e.stockArgs(), e.ownExe, e.root, io.Discard, &stderr, hooks)
	if code != 0 {
		t.Fatalf("post-compile drift exit=%d stderr=%s", code, stderr.String())
	}
	if stock.calls != 0 {
		t.Fatalf("stock called %d times, want 0 (reload recovered)", stock.calls)
	}
	if loads != 4 || compiles != 2 {
		t.Fatalf("loads=%d compiles=%d, want 4/2 (load reload + post-compile reload)", loads, compiles)
	}
}

// TestEditorSnapshotPersistentPostCompileDriftFallsBack pins
// the fail-closed side of the pre-publish verify.
func TestEditorSnapshotPersistentPostCompileDriftFallsBack(t *testing.T) {
	e := newTestEnv(t, `{"mode":"editor","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
	symPath := filepath.Join(e.egenDir, "EditorGenSymbol.json")
	if err := os.WriteFile(symPath, []byte(fakeSymbolDocDrifted), 0o644); err != nil {
		t.Fatal(err)
	}
	stock := &fakeStock{code: 7}
	hooks := testHooks(stock, e.files)
	hooks.LoadInputs = func(backend.LoadOptions) (backend.PreparedInputs, error) {
		data, err := os.ReadFile(symPath)
		if err != nil {
			return backend.PreparedInputs{}, err
		}
		return fakeInputsFromDoc(string(data), e.files), nil
	}
	realCompile := hooks.Compile
	flip := false
	hooks.Compile = func(in backend.PreparedInputs, opts backend.CompileOptions) (backend.VerifiedBundle, error) {
		flip = !flip
		doc := fakeSymbolDocDrifted
		if flip {
			doc = fakeSymbolDocV3
		}
		if err := os.WriteFile(symPath, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
		return realCompile(in, opts)
	}
	var stderr bytes.Buffer
	code := run(e.stockArgs(), e.ownExe, e.root, io.Discard, &stderr, hooks)
	if code != 7 || stock.calls != 1 {
		t.Fatalf("persistent post-compile drift: code=%d stock=%d, want stock fallback (7,1); stderr=%s", code, stock.calls, stderr.String())
	}
}

// TestWaitEditorQuiescent pins the storm-settle wait: a
// freshly-written editorGen dir blocks until its newest
// mtime ages past the quiet window; an aged dir and a
// missing dir return immediately.
func TestWaitEditorQuiescent(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "EditorGenSymbol.json")
	if err := os.WriteFile(file, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	aged := time.Now().Add(-10 * time.Second)
	if err := os.Chtimes(file, aged, aged); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	waitEditorQuiescent(dir)
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("aged dir waited %v, want immediate", elapsed)
	}
	// Fresh write: must wait for the quiet age to elapse.
	if err := os.WriteFile(file, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	waitEditorQuiescent(dir)
	if elapsed := time.Since(start); elapsed < 1200*time.Millisecond {
		t.Fatalf("fresh dir waited %v, want >= ~quiet age (1.5s)", elapsed)
	}
	// Missing dir: immediate.
	start = time.Now()
	waitEditorQuiescent(filepath.Join(dir, "nope"))
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("missing dir waited %v, want immediate", elapsed)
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

func TestDangerousPublishDoubleSwitch(t *testing.T) {
	t.Setenv("FCC_BUILD_KIND", "publish")
	cfgJSON := `{"mode":"dangerous","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__","allowlist":["Proj"]}`
	// Without the env unlock: stock.
	e := newTestEnv(t, cfgJSON, nil)
	stock := &fakeStock{}
	if code, _ := runWrap(e, stock, e.stockArgs()); code != 0 || stock.calls != 1 {
		t.Fatalf("dangerous locked: code=%d stock=%d, want stock", code, stock.calls)
	}
	// With env unlock: ours answers the publish invocation.
	t.Setenv("FC_WRAP_DANGEROUS", "1")
	stock2 := &fakeStock{}
	code, stderr := runWrap(e, stock2, e.stockArgs())
	if code != 0 || stock2.calls != 0 {
		t.Fatalf("dangerous unlocked: code=%d stock=%d stderr=%s", code, stock2.calls, stderr.String())
	}
	entries, _ := os.ReadDir(e.outDir)
	if len(entries) == 0 {
		t.Fatal("dangerous publish produced no output")
	}
	evs := telemetryEvents(t, filepath.Join(e.root, "..", "telemetry.jsonl"))
	found := false
	for _, ev := range evs {
		if ev.Dangerous {
			found = true
		}
	}
	if !found {
		t.Fatalf("no dangerous telemetry event: %+v", evs)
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
// serve/editor own preview/editor (debug) flows only;
// publish/build are stock-owned unless dangerous mode is
// unlocked by env or by slot-local consent; dangerous mode
// set but not unlocked never serves.
func TestResolveRoute(t *testing.T) {
	editor := Config{Mode: ModeEditor}
	serve := Config{Mode: ModeServe}
	off := Config{Mode: ModeOff}
	shadow := Config{Mode: ModeShadow}
	dangerLocked := Config{Mode: ModeDangerous}
	dangerOpen := Config{Mode: ModeDangerous, DangerousEnv: true}
	dangerLocal := Config{Mode: ModeDangerous, DangerousLocal: true}
	cases := []struct {
		name       string
		kind       string
		cfg        Config
		wantReason string
		wantDanger bool
	}{
		{"publish editor mode", "publish", editor, "publish-direct", false},
		{"build editor mode", "build", editor, "build-direct", false},
		{"publish serve mode", "publish", serve, "publish-direct", false},
		{"build serve mode", "build", serve, "build-direct", false},
		{"publish off mode", "publish", off, "publish-direct", false},
		{"publish shadow mode", "publish", shadow, "publish-direct", false},
		{"publish dangerous locked", "publish", dangerLocked, "publish-direct", false},
		{"publish dangerous open", "publish", dangerOpen, "", true},
		{"build dangerous open", "build", dangerOpen, "", true},
		{"publish dangerous slot consent", "publish", dangerLocal, "", true},
		{"build dangerous slot consent", "build", dangerLocal, "", true},
		{"preview editor mode", "preview", editor, "", false},
		{"empty kind editor mode", "", editor, "", false},
		{"editor kind dangerous locked", "editor", dangerLocked, "dangerous-not-unlocked", false},
		{"editor kind dangerous open", "editor", dangerOpen, "", false},
		{"unknown kind", "frobnicate", editor, "unsupported-build-kind:frobnicate", false},
		{"kind case folding", "Publish", serve, "publish-direct", false},
	}
	for _, tc := range cases {
		got := resolveRoute(tc.kind, tc.cfg)
		if got.stockReason != tc.wantReason || got.dangerous != tc.wantDanger {
			t.Errorf("%s: resolveRoute(%q, mode=%s env=%v) = %+v, want reason=%q dangerous=%v",
				tc.name, tc.kind, tc.cfg.Mode, tc.cfg.DangerousEnv, got, tc.wantReason, tc.wantDanger)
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

// TestEditorCarriesExeDirReleaseHint: the slot binary lives in
// the release dir, so the wrapper hands its own exe dir to the
// loader as a release hint — load must not depend on guessing
// the machine's install root (LocalAppData vs Program Files).
func TestEditorCarriesExeDirReleaseHint(t *testing.T) {
	e := newTestEnv(t, `{"mode":"serve","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
	stock := &fakeStock{}
	var got backend.LoadOptions
	hooks := Hooks{
		Stock: stock,
		LoadInputs: func(o backend.LoadOptions) (backend.PreparedInputs, error) {
			got = o
			return fakeInputs(e.files), nil
		},
		Compile: backend.New().Compile,
	}
	var stderr bytes.Buffer
	code := run(e.stockArgs(), e.ownExe, e.root, io.Discard, &stderr, hooks)
	if code != 0 {
		t.Fatalf("serve: code=%d stderr=%s, want ok", code, stderr.String())
	}
	want := filepath.Dir(e.ownExe)
	found := false
	for _, h := range got.ReleaseHints {
		if h == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("LoadOptions.ReleaseHints = %v, want exe dir %q", got.ReleaseHints, want)
	}
}

// TestEditorCompileFailurePrintsDiagnostics: on compile failure
// the wrapper prints the diagnostics (rule + message, capped)
// to stderr before falling back to stock, so the editor output
// carries the reason instead of only a count in telemetry.
func TestEditorCompileFailurePrintsDiagnostics(t *testing.T) {
	e := newTestEnv(t, `{"mode":"serve","stockExe":"__STOCK__","cacheRoot":"__CACHE__","telemetryPath":"__TELEMETRY__"}`, nil)
	stock := &fakeStock{}
	hooks := Hooks{
		Stock:      stock,
		LoadInputs: func(backend.LoadOptions) (backend.PreparedInputs, error) { return fakeInputs(e.files), nil },
		Compile: func(backend.PreparedInputs, backend.CompileOptions) (backend.VerifiedBundle, error) {
			return backend.VerifiedBundle{Diagnostics: []contract.Diagnostic{
				{Rule: "test/rule", Message: "boom diag"},
			}}, errors.New("backend: compile failed: 1 error(s)")
		},
	}
	var stderr bytes.Buffer
	code := run(e.stockArgs(), e.ownExe, e.root, io.Discard, &stderr, hooks)
	if code != 0 || stock.calls != 1 {
		t.Fatalf("code=%d stock=%d, want stock fallback exit 0", code, stock.calls)
	}
	if !strings.Contains(stderr.String(), "test/rule") || !strings.Contains(stderr.String(), "boom diag") {
		t.Fatalf("stderr missing diagnostics before fallback: %q", stderr.String())
	}
}

// TestResolveStockExeFindsSiblingFccompile: without a .real
// backup the plain fccompile.exe beside the wrapper (same slot
// dir, any install root) is the stock to delegate to, ahead of
// any guessed standard release path.
func TestResolveStockExeFindsSiblingFccompile(t *testing.T) {
	dir := t.TempDir()
	own := filepath.Join(dir, "fccompile_external.exe")
	sibling := filepath.Join(dir, "fccompile.exe")
	if err := os.WriteFile(sibling, []byte("stock-sibling"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FC_WRAP_STOCK_EXE", "")
	t.Setenv("CRAFTLAND_STOCK_RELEASE", "")
	if got := resolveStockExe(Config{}, own); got != sibling {
		t.Fatalf("resolveStockExe = %q, want sibling %q", got, sibling)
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
