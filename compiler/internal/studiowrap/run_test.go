package studiowrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"craftland/compiler/backend"
	"craftland/compiler/contract"
)

type harness struct {
	root      string
	assets    string
	egen      string
	stock     string
	cacheRoot string
	telemetry string
	env       map[string]string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	root := t.TempDir()
	h := &harness{
		root:      root,
		assets:    filepath.Join(root, "Assets"),
		egen:      filepath.Join(root, "Temp", "UGCLanguage", "editorGen"),
		stock:     filepath.Join(root, "bin", "fccompile_external_OB56.exe"),
		cacheRoot: filepath.Join(root, "cache"),
		telemetry: filepath.Join(root, "telemetry.jsonl"),
		// Existing serve tests assert full-load behavior (load/compile
		// counts). Opt out of the fast-identity shortcut here; the
		// dedicated fastid tests re-enable it explicitly.
		env: map[string]string{"FC_FAST_IDENTITY": "off"},
	}
	if err := os.MkdirAll(h.assets, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(h.egen, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(h.stock), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.assets, "Main.fcg"), []byte("static graph Main {\n  Count int = 1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.egen, "EditorGenSymbol.json"), []byte(`{"NameSpace":{"Name":"AAAA","UIDSeed":100017}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.egen, "EditorGenLib.fcc"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.stock, []byte("stock"), 0o644); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *harness) outAbs() string {
	return filepath.Join(h.root, "Temp", "UGCLanguage", "compiled")
}

func (h *harness) args() []string {
	return []string{
		"-i", "Assets",
		"-o", "Temp/UGCLanguage/compiled",
		"-e", "Temp/UGCLanguage/editorGen",
		"-s", "Temp/UGCLanguage/editorGen/EditorGenSymbol.json",
		"-g", "-bnd", "-----------boundary-----------", "-d",
	}
}

func (h *harness) config(comp Compiler, runner StockRunner) Config {
	return Config{
		Args:          h.args(),
		Cwd:           h.root,
		ExeDir:        filepath.Dir(h.stock),
		Getenv:        func(key string) string { return h.env[key] },
		Stdout:        &bytes.Buffer{},
		Stderr:        &bytes.Buffer{},
		StockPath:     h.stock,
		CacheRoot:     h.cacheRoot,
		TelemetryPath: h.telemetry,
		Workers:       2,
		LockTimeout:   time.Second,
		LockPoll:      2 * time.Millisecond,
		Compiler:      comp,
		Runner:        runner,
		Now:           func() time.Time { return time.Date(2026, 12, 18, 1, 2, 3, 0, time.UTC) },
	}
}

func (h *harness) events(t *testing.T) []telemetryEvent {
	t.Helper()
	raw, err := os.ReadFile(h.telemetry)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var out []telemetryEvent
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var event telemetryEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("telemetry line %q: %v", line, err)
		}
		out = append(out, event)
	}
	return out
}

type fakeCompiler struct {
	mu           sync.Mutex
	name         string
	version      string
	loadCalls    int
	compileCalls int
	loadOptions  []backend.LoadOptions
	compileOpts  []contract.CompileOptions
	loadFn       func(context.Context, backend.LoadOptions) (contract.PreparedInputs, error)
	compileFn    func(context.Context, contract.PreparedInputs, contract.CompileOptions) (contract.VerifiedBundle, error)
	loadErr      error
	compileErr   error
	files        map[string][]byte
	diagnostics  []contract.Diagnostic
}

func newFakeCompiler() *fakeCompiler {
	return &fakeCompiler{
		name:    contract.GeneratorName,
		version: contract.GeneratorVersion,
		files: map[string][]byte{
			"ScriptManifest.json": []byte("{\"GraphID2Path\":{}}\n"),
			"AAAA.fccb":           []byte("assembly-bytes"),
		},
	}
}

func (f *fakeCompiler) Name() string {
	if f.name != "" {
		return f.name
	}
	return contract.GeneratorName
}

func (f *fakeCompiler) Version() string {
	if f.version != "" {
		return f.version
	}
	return contract.GeneratorVersion
}

func (f *fakeCompiler) Dialect() string { return "ob56-1.14.0" }

func fakeInputs(opts backend.LoadOptions) contract.PreparedInputs {
	kind := opts.Kind
	if kind == "" {
		kind = contract.InvocationPreview
	}
	return contract.PreparedInputs{
		ProjectID:      opts.ProjectID,
		Kind:           kind,
		Root:           opts.Root,
		AssetsDir:      opts.AssetsDir,
		EditorGenDir:   opts.EditorGenDir,
		CompilerPath:   opts.CompilerPath,
		ToolchainDir:   opts.ToolchainDir,
		DialectID:      "ob56-1.14.0",
		CompilerHash:   strings.Repeat("a", 64),
		LibrariesHash:  strings.Repeat("b", 64),
		MirrorHash:     strings.Repeat("c", 64),
		ProfileHash:    "profile",
		RegistryHash:   "registry",
		EditorStable:   "stable:" + strings.Repeat("d", 64),
		EditorVolatile: "generation:" + strings.Repeat("e", 64),
		Seed:           100017,
		EffectiveSeed:  100017,
		Debug:          opts.Debug,
		Optimize:       opts.Optimize,
		Sources:        []contract.SourceFile{{Path: "Main.fcg", SHA256: strings.Repeat("1", 64), Size: 30}},
		EditorGenFiles: []contract.SourceFile{{Path: "EditorGenSymbol.json", SHA256: strings.Repeat("2", 64), Size: 50}},
	}
}

func fakeBundle(in contract.PreparedInputs, name, version string, files map[string][]byte) contract.VerifiedBundle {
	if len(files) == 0 {
		files = map[string][]byte{"ScriptManifest.json": []byte("{\"GraphID2Path\":{}}\n")}
	}
	id := in.Identity(name, version, contract.ValidatorVersion)
	return contract.VerifiedBundle{
		Identity:        id,
		Producer:        id.Producer,
		ProducerVersion: id.ProducerVersion,
		Files:           files,
		Proof:           contract.ProofFor(id, files),
		Validation:      contract.ValidationResult{Valid: true},
	}
}

func (f *fakeCompiler) LoadInputs(ctx context.Context, opts backend.LoadOptions) (contract.PreparedInputs, error) {
	f.mu.Lock()
	f.loadCalls++
	f.loadOptions = append(f.loadOptions, opts)
	loadFn := f.loadFn
	loadErr := f.loadErr
	f.mu.Unlock()
	if loadFn != nil {
		return loadFn(ctx, opts)
	}
	if loadErr != nil {
		return contract.PreparedInputs{}, loadErr
	}
	return fakeInputs(opts), nil
}

// fakeSession adapts the fake compiler's LoadInputs/Compile pair to
// the Session surface the wrapper now consumes.
type fakeSession struct {
	fake *fakeCompiler
	in   contract.PreparedInputs
}

func (s *fakeSession) Inputs() contract.PreparedInputs { return s.in }

func (s *fakeSession) Compile(ctx context.Context, opts contract.CompileOptions) (contract.VerifiedBundle, error) {
	return s.fake.Compile(ctx, s.in, opts)
}

func (f *fakeCompiler) LoadSession(ctx context.Context, opts backend.LoadOptions) (Session, error) {
	in, err := f.LoadInputs(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &fakeSession{fake: f, in: in}, nil
}

func (f *fakeCompiler) Compile(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions) (contract.VerifiedBundle, error) {
	f.mu.Lock()
	f.compileCalls++
	f.compileOpts = append(f.compileOpts, opts)
	compileFn := f.compileFn
	compileErr := f.compileErr
	files := f.files
	diagnostics := f.diagnostics
	name, version := f.Name(), f.Version()
	f.mu.Unlock()
	if compileFn != nil {
		return compileFn(ctx, in, opts)
	}
	bundle := fakeBundle(in, name, version, files)
	if compileErr != nil {
		bundle.Diagnostics = diagnostics
		bundle.Validation = contract.ValidationResult{Valid: false, Errors: []string{compileErr.Error()}}
		return bundle, compileErr
	}
	return bundle, nil
}

func (f *fakeCompiler) counts() (loads, compiles int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.loadCalls, f.compileCalls
}

func (f *fakeCompiler) lastCompileOptions() contract.CompileOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.compileOpts) == 0 {
		return contract.CompileOptions{}
	}
	return f.compileOpts[len(f.compileOpts)-1]
}

type runnerCall struct {
	exe  string
	args []string
	dir  string
}

type fakeRunner struct {
	mu    sync.Mutex
	calls []runnerCall
	code  int
	fn    func(context.Context, string, []string, string) int
}

func (r *fakeRunner) Run(ctx context.Context, exe string, args []string, dir string, stdout, stderr io.Writer) int {
	r.mu.Lock()
	r.calls = append(r.calls, runnerCall{exe: exe, args: append([]string(nil), args...), dir: dir})
	fn := r.fn
	code := r.code
	r.mu.Unlock()
	if fn != nil {
		return fn(ctx, exe, args, dir)
	}
	return code
}

func (r *fakeRunner) recorded() []runnerCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]runnerCall, len(r.calls))
	copy(out, r.calls)
	return out
}

func TestWrapperPassesDialectProfileParameters(t *testing.T) {
	h := newHarness(t)
	h.env["FC_WRAPPER_DIALECT_PROFILES"] = "config/profiles-alt.json"
	h.env["FC_WRAPPER_DIALECT_ID"] = "reviewed-alt-1.0"
	comp := newFakeCompiler()
	if exit := Run(context.Background(), h.config(comp, &fakeRunner{})); exit != 0 {
		t.Fatalf("run exit = %d", exit)
	}
	comp.mu.Lock()
	defer comp.mu.Unlock()
	if len(comp.loadOptions) != 1 {
		t.Fatalf("LoadInputs calls = %d", len(comp.loadOptions))
	}
	opts := comp.loadOptions[0]
	if opts.DialectID != "reviewed-alt-1.0" ||
		opts.DialectProfilesPath != filepath.Join(h.root, "config", "profiles-alt.json") {
		t.Fatalf("dialect parameters = id %q path %q", opts.DialectID, opts.DialectProfilesPath)
	}
}

func TestPreviewCompileCacheHitAndAtomicSwap(t *testing.T) {
	h := newHarness(t)
	comp := newFakeCompiler()
	runner := &fakeRunner{}
	if exit := Run(context.Background(), h.config(comp, runner)); exit != 0 {
		t.Fatalf("first run exit = %d", exit)
	}
	if got := runner.recorded(); len(got) != 0 {
		t.Fatalf("stock runner called on preview success: %+v", got)
	}
	loads, compiles := comp.counts()
	if loads != 1 || compiles != 1 {
		t.Fatalf("compiler counts = loads %d compiles %d, want 1/1", loads, compiles)
	}
	opts := comp.lastCompileOptions()
	if opts.Workers != 2 || opts.CacheDir != filepath.Join(h.cacheRoot, "v2", "inc") {
		t.Fatalf("compile options = %+v", opts)
	}
	for name, want := range comp.files {
		got, err := os.ReadFile(filepath.Join(h.outAbs(), name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("output %s = %q (err %v), want %q", name, got, err, want)
		}
	}
	events := h.events(t)
	if len(events) != 1 {
		t.Fatalf("telemetry events = %d, want 1", len(events))
	}
	first := events[0]
	if first.Route != "emitter-compile" || first.Exit != 0 || first.CacheHit || first.Kind != "preview" {
		t.Fatalf("first telemetry = %+v", first)
	}
	if first.Files != 2 || first.Bytes != int64(len(comp.files["ScriptManifest.json"])+len(comp.files["AAAA.fccb"])) {
		t.Fatalf("first telemetry sizes = %+v", first)
	}
	if first.Producer != contract.GeneratorName || first.ProducerVersion != contract.GeneratorVersion || first.IdentityKey == "" {
		t.Fatalf("first telemetry identity = %+v", first)
	}

	// Leave stale content in the output tree; the cache hit must swap in a
	// clean tree without stock involvement or recompilation.
	if err := os.WriteFile(filepath.Join(h.outAbs(), "stale.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	comp2 := newFakeCompiler()
	comp2.compileErr = errors.New("cache hit must not compile")
	if exit := Run(context.Background(), h.config(comp2, runner)); exit != 0 {
		t.Fatalf("second run exit = %d", exit)
	}
	loads, compiles = comp2.counts()
	if loads != 1 || compiles != 0 {
		t.Fatalf("second compiler counts = loads %d compiles %d, want 1/0", loads, compiles)
	}
	if _, err := os.Stat(filepath.Join(h.outAbs(), "stale.txt")); !os.IsNotExist(err) {
		t.Fatalf("stale output survived atomic swap: %v", err)
	}
	for name, want := range comp.files {
		got, err := os.ReadFile(filepath.Join(h.outAbs(), name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("second output %s = %q (err %v), want %q", name, got, err, want)
		}
	}
	events = h.events(t)
	if len(events) != 2 {
		t.Fatalf("telemetry events = %d, want 2", len(events))
	}
	second := events[1]
	if second.Route != "emitter-cache-hit" || !second.CacheHit || second.Exit != 0 {
		t.Fatalf("second telemetry = %+v", second)
	}
	parent := filepath.Dir(h.outAbs())
	err := filepath.WalkDir(parent, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if strings.Contains(name, ".stage-") || strings.Contains(name, ".old-") {
			t.Fatalf("leftover staging path %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPublishAndDelegatedFlagsGoStockDirect(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		env        map[string]string
		wantReason string
		wantKind   string
		code       int
	}{
		{"publish", nil, map[string]string{"FCC_BUILD_KIND": "publish"}, "publish-direct", "publish", 7},
		{"build", nil, map[string]string{"FCC_BUILD_KIND": "build"}, "build-direct", "build", 0},
		{"release", append(canonicalArgs("-d"), "-c"), nil, "delegate-token:-c", "", 0},
		{"help", []string{"-h"}, nil, "delegate-token:-h", "", 0},
		{"unknown", append(canonicalArgs("-d"), "-x"), nil, "unknown-flag:-x", "", 0},
		{"missing required", []string{"-i", "Assets"}, nil, "missing-required:-o", "", 0},
		{"multi input", []string{"-i", "Assets;Other", "-o", "o", "-e", "e", "-s", "s"}, nil, "unsupported-multiple-inputs", "", 0},
		{"unsupported kind", nil, map[string]string{"FCC_BUILD_KIND": "staging"}, "unsupported-build-kind:staging", "staging", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.env = tc.env
			comp := newFakeCompiler()
			runner := &fakeRunner{code: tc.code}
			cfg := h.config(comp, runner)
			if tc.args != nil {
				cfg.Args = tc.args
			}
			if exit := Run(context.Background(), cfg); exit != tc.code {
				t.Fatalf("exit = %d, want %d", exit, tc.code)
			}
			loads, compiles := comp.counts()
			if loads != 0 || compiles != 0 {
				t.Fatalf("compiler called on direct route: loads %d compiles %d", loads, compiles)
			}
			calls := runner.recorded()
			if len(calls) != 1 {
				t.Fatalf("stock calls = %d, want 1", len(calls))
			}
			if calls[0].exe != h.stock || calls[0].dir != h.root || !reflect.DeepEqual(calls[0].args, cfg.Args) {
				t.Fatalf("stock invocation = %+v, want args %v", calls[0], cfg.Args)
			}
			events := h.events(t)
			if len(events) != 1 {
				t.Fatalf("telemetry events = %d, want 1", len(events))
			}
			ev := events[0]
			if ev.Route != "stock-direct" || ev.Reason != tc.wantReason || ev.Exit != tc.code {
				t.Fatalf("telemetry = %+v, want reason %q", ev, tc.wantReason)
			}
			if tc.wantKind != "" && ev.Kind != tc.wantKind {
				t.Fatalf("telemetry kind = %q, want %q", ev.Kind, tc.wantKind)
			}
		})
	}
}

func TestPreviewFallbacksToStock(t *testing.T) {
	t.Run("snapshot canceled", func(t *testing.T) {
		h := newHarness(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		comp := newFakeCompiler()
		comp.loadFn = func(ctx context.Context, _ backend.LoadOptions) (contract.PreparedInputs, error) {
			cancel()
			return contract.PreparedInputs{}, ctx.Err()
		}
		runner := &fakeRunner{}
		if exit := Run(ctx, h.config(comp, runner)); exit != 1 || len(runner.recorded()) != 0 {
			t.Fatalf("canceled snapshot: exit %d, stock calls %+v", exit, runner.recorded())
		}
		if event := h.events(t)[0]; event.Route != "error" || event.Reason != "canceled:context canceled" {
			t.Fatalf("telemetry = %+v", event)
		}
	})

	t.Run("snapshot failure", func(t *testing.T) {
		h := newHarness(t)
		comp := newFakeCompiler()
		comp.loadErr = errors.New("snapshot boom")
		runner := &fakeRunner{code: 3}
		if exit := Run(context.Background(), h.config(comp, runner)); exit != 3 {
			t.Fatalf("exit = %d, want 3", exit)
		}
		loads, compiles := comp.counts()
		if loads != 1 || compiles != 0 {
			t.Fatalf("compiler counts = %d/%d, want 1/0", loads, compiles)
		}
		calls := runner.recorded()
		if len(calls) != 1 || !reflect.DeepEqual(calls[0].args, h.args()) {
			t.Fatalf("stock calls = %+v", calls)
		}
		ev := h.events(t)[0]
		if ev.Route != "stock-fallback" || ev.Reason != "snapshot:snapshot boom" || ev.Exit != 3 {
			t.Fatalf("telemetry = %+v", ev)
		}
	})

	t.Run("compile failure", func(t *testing.T) {
		h := newHarness(t)
		comp := newFakeCompiler()
		comp.compileErr = errors.New("compile boom")
		comp.diagnostics = []contract.Diagnostic{{Severity: "error", Code: "E_TEST", Message: "boom"}}
		runner := &fakeRunner{code: 4}
		if exit := Run(context.Background(), h.config(comp, runner)); exit != 4 {
			t.Fatalf("exit = %d, want 4", exit)
		}
		if _, err := os.Stat(h.outAbs()); !os.IsNotExist(err) {
			t.Fatalf("wrapper wrote output on compile failure: %v", err)
		}
		calls := runner.recorded()
		if len(calls) != 1 || !reflect.DeepEqual(calls[0].args, h.args()) {
			t.Fatalf("stock calls = %+v", calls)
		}
		ev := h.events(t)[0]
		if ev.Route != "stock-fallback" || ev.Reason != "compile:compile boom" || ev.Exit != 4 {
			t.Fatalf("telemetry = %+v", ev)
		}
		if ev.Diagnostics != 1 || ev.Validation == nil || ev.Validation.Valid {
			t.Fatalf("telemetry diagnostics/validation = %+v", ev)
		}
	})

	t.Run("validation invalid", func(t *testing.T) {
		h := newHarness(t)
		comp := newFakeCompiler()
		comp.compileFn = func(_ context.Context, in contract.PreparedInputs, _ contract.CompileOptions) (contract.VerifiedBundle, error) {
			b := fakeBundle(in, comp.Name(), comp.Version(), comp.files)
			b.Validation = contract.ValidationResult{Valid: false, Errors: []string{"invalid"}}
			return b, nil
		}
		runner := &fakeRunner{code: 6}
		if exit := Run(context.Background(), h.config(comp, runner)); exit != 6 {
			t.Fatalf("exit = %d, want 6", exit)
		}
		ev := h.events(t)[0]
		if ev.Route != "stock-fallback" || ev.Reason != "validation-failed" || ev.Exit != 6 {
			t.Fatalf("telemetry = %+v", ev)
		}
		// Invalid bundles are never cached.
		if _, err := os.Stat(filepath.Join(h.cacheRoot, "bundles")); !os.IsNotExist(err) {
			t.Fatalf("invalid bundle reached cache: %v", err)
		}
	})

	t.Run("symbol path mismatch", func(t *testing.T) {
		h := newHarness(t)
		comp := newFakeCompiler()
		runner := &fakeRunner{}
		cfg := h.config(comp, runner)
		cfg.Args = []string{
			"-i", "Assets",
			"-o", "Temp/UGCLanguage/compiled",
			"-e", "Temp/UGCLanguage/editorGen",
			"-s", "Temp/UGCLanguage/other/EditorGenSymbol.json",
		}
		if exit := Run(context.Background(), cfg); exit != 0 {
			t.Fatalf("exit = %d, want 0", exit)
		}
		if loads, _ := comp.counts(); loads != 0 {
			t.Fatalf("compiler loaded inputs on symbol mismatch")
		}
		ev := h.events(t)[0]
		if ev.Route != "stock-fallback" || ev.Reason != "unsupported-symbol-path" {
			t.Fatalf("telemetry = %+v", ev)
		}
		calls := runner.recorded()
		if len(calls) != 1 || !reflect.DeepEqual(calls[0].args, cfg.Args) {
			t.Fatalf("stock calls = %+v", calls)
		}
	})

	t.Run("output failure", func(t *testing.T) {
		h := newHarness(t)
		if err := os.MkdirAll(filepath.Dir(h.outAbs()), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(h.outAbs(), []byte("existing-file"), 0o644); err != nil {
			t.Fatal(err)
		}
		comp := newFakeCompiler()
		runner := &fakeRunner{code: 8}
		if exit := Run(context.Background(), h.config(comp, runner)); exit != 8 {
			t.Fatalf("exit = %d, want 8", exit)
		}
		raw, err := os.ReadFile(h.outAbs())
		if err != nil || string(raw) != "existing-file" {
			t.Fatalf("existing output file changed: %q (err %v)", raw, err)
		}
		ev := h.events(t)[0]
		if ev.Route != "stock-fallback" || !strings.HasPrefix(ev.Reason, "output:") || ev.Exit != 8 {
			t.Fatalf("telemetry = %+v", ev)
		}
		if calls := runner.recorded(); len(calls) != 1 {
			t.Fatalf("stock calls = %d, want 1", len(calls))
		}
	})
}

func TestCacheCorruptionRebuildsAndWarns(t *testing.T) {
	h := newHarness(t)
	runner := &fakeRunner{}
	comp := newFakeCompiler()
	if exit := Run(context.Background(), h.config(comp, runner)); exit != 0 {
		t.Fatalf("first run exit = %d", exit)
	}
	first := h.events(t)[0]
	entry := filepath.Join(h.cacheRoot, "v2", "l3", first.IdentityKey[:2], first.IdentityKey, "files", "ScriptManifest.json")
	if err := os.WriteFile(entry, []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	comp2 := newFakeCompiler()
	if exit := Run(context.Background(), h.config(comp2, runner)); exit != 0 {
		t.Fatalf("second run exit = %d", exit)
	}
	if _, compiles := comp2.counts(); compiles != 1 {
		t.Fatalf("corrupt cache entry did not trigger recompile: compiles=%d", compiles)
	}
	second := h.events(t)[1]
	if second.Route != "emitter-compile" || !strings.Contains(second.Warning, "cache: corrupt entry") {
		t.Fatalf("second telemetry = %+v", second)
	}
	comp3 := newFakeCompiler()
	comp3.compileErr = errors.New("repaired cache must hit")
	if exit := Run(context.Background(), h.config(comp3, runner)); exit != 0 {
		t.Fatalf("third run exit = %d", exit)
	}
	if _, compiles := comp3.counts(); compiles != 0 {
		t.Fatalf("repaired cache still missed: compiles=%d", compiles)
	}
	third := h.events(t)[2]
	if third.Route != "emitter-cache-hit" || third.Warning != "" {
		t.Fatalf("third telemetry = %+v", third)
	}
	if _, err := os.Stat(entry); err != nil {
		t.Fatalf("cache entry not rebuilt: %v", err)
	}
}

func TestProjectLockSerializesConcurrentBuilds(t *testing.T) {
	h := newHarness(t)
	started := make(chan struct{})
	release := make(chan struct{})
	comp1 := newFakeCompiler()
	comp1.compileFn = func(_ context.Context, in contract.PreparedInputs, _ contract.CompileOptions) (contract.VerifiedBundle, error) {
		close(started)
		<-release
		return fakeBundle(in, comp1.Name(), comp1.Version(), comp1.files), nil
	}
	runner := &fakeRunner{}
	firstDone := make(chan int, 1)
	go func() {
		firstDone <- Run(context.Background(), h.config(comp1, runner))
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first build did not start compiling")
	}
	comp2 := newFakeCompiler()
	secondStarted := make(chan struct{})
	secondDone := make(chan int, 1)
	go func() {
		close(secondStarted)
		secondDone <- Run(context.Background(), h.config(comp2, runner))
	}()
	<-secondStarted
	time.Sleep(100 * time.Millisecond)
	if loads, _ := comp2.counts(); loads != 0 {
		t.Fatal("second build passed project lock while first was compiling")
	}
	select {
	case exit := <-secondDone:
		t.Fatalf("second build finished early with exit %d", exit)
	default:
	}
	close(release)
	if exit := <-firstDone; exit != 0 {
		t.Fatalf("first exit = %d", exit)
	}
	select {
	case exit := <-secondDone:
		if exit != 0 {
			t.Fatalf("second exit = %d", exit)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second build did not finish after first released lock")
	}
	if loads, compiles := comp2.counts(); loads != 1 || compiles != 0 {
		t.Fatalf("second compiler counts = %d/%d, want cache hit without compile", loads, compiles)
	}
	events := h.events(t)
	if len(events) != 2 {
		t.Fatalf("telemetry events = %d, want 2", len(events))
	}
	var routes []string
	for _, ev := range events {
		if ev.Exit != 0 {
			t.Fatalf("telemetry exit = %+v", ev)
		}
		routes = append(routes, ev.Route)
	}
	sort.Strings(routes)
	want := []string{"emitter-cache-hit", "emitter-compile"}
	if !reflect.DeepEqual(routes, want) {
		t.Fatalf("routes = %v, want %v", routes, want)
	}
	// The lock file itself is persistent by design; both finished runs must
	// have released the OS lock so a new build can acquire it immediately.
	lockPath := filepath.Join(h.cacheRoot, "locks", lockNameForPath(h.root))
	lk, err := acquireProjectLock(context.Background(), lockPath, 100*time.Millisecond, 5*time.Millisecond)
	if err != nil {
		t.Fatalf("project lock still held after runs: %v", err)
	}
	lk.Release()
}

func TestProjectLockBusyIsError(t *testing.T) {
	h := newHarness(t)
	lockPath := filepath.Join(h.cacheRoot, "locks", lockNameForPath(h.root))
	held, err := acquireProjectLock(context.Background(), lockPath, time.Second, 5*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	comp := newFakeCompiler()
	runner := &fakeRunner{}
	cfg := h.config(comp, runner)
	cfg.LockTimeout = 40 * time.Millisecond
	if exit := Run(context.Background(), cfg); exit != 1 {
		t.Fatalf("exit = %d, want 1", exit)
	}
	if loads, compiles := comp.counts(); loads != 0 || compiles != 0 {
		t.Fatalf("compiler called while lock busy: %d/%d", loads, compiles)
	}
	if calls := runner.recorded(); len(calls) != 0 {
		t.Fatalf("stock called while lock busy: %+v", calls)
	}
	ev := h.events(t)[0]
	if ev.Route != "error" || !strings.HasPrefix(ev.Reason, "lock:") || ev.Exit != 1 {
		t.Fatalf("telemetry = %+v", ev)
	}
}

func TestFindStockCompiler(t *testing.T) {
	dir := t.TempDir()
	if got := findStockCompiler(dir); got != "" {
		t.Fatalf("empty dir = %q, want empty", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "fccompile_external_1234567g.exe"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := findStockCompiler(dir); got != "" {
		t.Fatalf("invalid hash suffix = %q, want empty", got)
	}
	hashed := filepath.Join(dir, "fccompile_external_1234abcd.exe")
	if err := os.WriteFile(hashed, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := findStockCompiler(dir); got != hashed {
		t.Fatalf("hash sibling = %q, want %q", got, hashed)
	}
	primary := filepath.Join(dir, "fccompile_external.real.exe")
	if err := os.WriteFile(primary, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := findStockCompiler(dir); got != primary {
		t.Fatalf("primary = %q, want %q", got, primary)
	}
	// A sibling whose bytes equal this test binary (our installed
	// slot copies under other names) must be skipped: delegation
	// must never loop back to ourselves.
	dir2 := t.TempDir()
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ownBytes, err := os.ReadFile(own)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir2, "fccompile_external_OB56.exe"), ownBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	realStock := filepath.Join(dir2, "fccompile.exe")
	if err := os.WriteFile(realStock, []byte("stock"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := findStockCompiler(dir2); got != realStock {
		t.Fatalf("self-skip = %q, want %q", got, realStock)
	}
}

func TestOutputErrorAndEmptyArgs(t *testing.T) {
	if err := writeBundleAtomic("", map[string][]byte{"a": []byte("x")}); !errors.Is(err, errEmptyOutput) {
		t.Fatalf("empty output error = %v", err)
	}
	if err := writeBundleAtomic(t.TempDir(), nil); err == nil {
		t.Fatal("empty bundle accepted")
	}
	out := filepath.Join(t.TempDir(), "out")
	if err := writeBundleAtomic(out, map[string][]byte{"../evil": []byte("x")}); err == nil {
		t.Fatal("unsafe output name accepted")
	}
	if err := writeBundleAtomic(out, map[string][]byte{"StringCollection.json": []byte("{}")}); err == nil {
		t.Fatal("StringCollection.json accepted in output bundle")
	}
}
