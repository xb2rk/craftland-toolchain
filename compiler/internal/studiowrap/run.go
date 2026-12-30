package studiowrap

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/parity"
	"craftland/compiler/internal/session"
)

// StockRunner executes the real stock compiler. The process
// machinery lives in the binary (cmd/fcwrap), not here: this
// package stays free of os/exec (archguard core purity), and
// tests inject fakes through the same seam.
type StockRunner interface {
	Run(exe string, args []string, dir string, stdout, stderr io.Writer) int
}

// Hooks are the injectable dependencies of Run (stock execution
// and the backend compile seam) so routing is hermetically
// testable without a real stock binary.
type Hooks struct {
	Stock      StockRunner
	LoadInputs func(backend.LoadOptions) (backend.PreparedInputs, error)
	Compile    func(backend.PreparedInputs, backend.CompileOptions) (backend.VerifiedBundle, error)
}

func defaultHooks(stock StockRunner) Hooks {
	b := backend.New()
	return Hooks{
		Stock:      stock,
		LoadInputs: backend.LoadInputs,
		Compile:    b.Compile,
	}
}

// Run is the slot entry point: ownExe is this wrapper binary's
// path (used for stock discovery and self-delegation guard),
// cwd is the invocation working directory (Studio = project
// root), stock is the production process runner supplied by
// the binary. Returns the process exit code; output always
// comes from exactly one producer (stock or ours), never both.
func Run(args []string, ownExe, cwd string, stdout, stderr io.Writer, stock StockRunner) int {
	return run(args, ownExe, cwd, stdout, stderr, defaultHooks(stock))
}

func run(args []string, ownExe, cwd string, stdout, stderr io.Writer, hooks Hooks) int {
	exeDir := filepath.Dir(ownExe)
	cleaned, dev := extractDevFlags(args)
	parsed := parseInvocation(cleaned)
	kind := strings.TrimSpace(os.Getenv("FCC_BUILD_KIND"))

	// Project root estimate for config discovery (from -i).
	projectRoot := ""
	if v := parsed.values["-i"]; v != "" {
		projectRoot = filepath.Dir(resolvePath(cwd, v))
	}
	cfgPath := FindConfigFile(dev.configPath, projectRoot, exeDir)
	cfg, cfgWarning := resolveConfig(cfgPath, dev)
	cfg.DangerousLocal = slotDangerousConsent(exeDir)

	event := newEvent(kind, cfg.Mode, filepath.Base(projectRoot))
	event.Purpose = strings.TrimSpace(os.Getenv("FCC_COMPILE_PURPOSE"))
	event.TraceID = strings.TrimSpace(os.Getenv("FCC_TRACE_ID"))
	event.EditorDigest = strings.TrimSpace(os.Getenv("FCC_EDITORGEN_DIGEST"))
	if cfgWarning != "" {
		event.Warning = cfgWarning
	}
	finish := func(status, reason string, code int) int {
		event.Status = status
		event.Reason = reason
		event.Exit = code
		if err := appendTelemetry(cfg.TelemetryPathOrDefault(), event); err != nil {
			fmt.Fprintf(stderr, "fcwrap: telemetry: %v\n", err)
		}
		return code
	}
	warn := func(format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		if event.Warning != "" {
			event.Warning += "; "
		}
		event.Warning += msg
		fmt.Fprintf(stderr, "fcwrap: %s\n", msg)
	}

	stockExe := resolveStockExe(cfg, ownExe)
	runStock := func(reason string) int {
		if stockExe == "" {
			fmt.Fprintf(stderr, "fcwrap: stock compiler not found (set stockExe in config or FC_WRAP_STOCK_EXE)\n")
			return finish("error", "stock-not-found:"+reason, 1)
		}
		code := hooks.Stock.Run(stockExe, cleaned, cwd, stdout, stderr)
		return finish("stock-direct", reason, code)
	}

	if parsed.delegateReason != "" {
		return runStock(parsed.delegateReason)
	}

	// Invocation kind routing: serve/editor own the
	// preview/editor (debug) flows; publish/build are
	// stock-owned unless dangerous mode is unlocked — the
	// explicit experiment switch for answering publish/build
	// with this compiler (see resolveRoute).
	r := resolveRoute(kind, cfg)
	if r.stockReason != "" {
		return runStock(r.stockReason)
	}
	if r.dangerous {
		event.Dangerous = true
		warn("DANGEROUS: %s invocation answered by this compiler (publish replacement)", strings.ToLower(kind))
	}
	if reason := modeStockReason(cfg.Mode); reason != "" {
		return runStock(reason)
	}

	assetsAbs := resolvePath(cwd, parsed.values["-i"])
	outAbs := resolvePath(cwd, parsed.values["-o"])
	egenAbs := resolvePath(cwd, parsed.values["-e"])
	symbolAbs := resolvePath(cwd, parsed.values["-s"])
	if info, err := os.Stat(symbolAbs); err == nil && info.IsDir() {
		symbolAbs = filepath.Join(symbolAbs, "EditorGenSymbol.json")
	}
	if !samePath(symbolAbs, filepath.Join(egenAbs, "EditorGenSymbol.json")) {
		return runStock("unsupported-symbol-path")
	}
	rootAbs := projectRoot
	if !projectAllowed(cfg.Allowlist, rootAbs, cwd) {
		return runStock("not-allowlisted")
	}
	if cfg.Mode == ModeDangerous && len(cfg.Allowlist) == 0 {
		return runStock("dangerous-needs-allowlist")
	}

	cacheRoot := cfg.CacheRootOrDefault()
	lock, err := acquireProjectLock(filepath.Join(cacheRoot, "locks", lockNameForPath(rootAbs)), cfg.LockTimeout(), 100*time.Millisecond)
	if err != nil {
		fmt.Fprintf(stderr, "fcwrap: project lock: %v\n", err)
		return finish("error", "lock:"+err.Error(), 1)
	}
	defer lock.Release()

	var store *blobstore.Store
	if cfg.CacheEnabled {
		policy := blobstore.DefaultPolicy(cacheRoot)
		if cfg.CacheMaxBytes > 0 {
			policy.MaxBytes = cfg.CacheMaxBytes
		}
		if cfg.CacheMaxAgeDays > 0 {
			policy.MaxAge = time.Duration(cfg.CacheMaxAgeDays) * 24 * time.Hour
		}
		if st, oerr := blobstore.Open(policy); oerr == nil {
			store = st
		} else {
			warn("cache-open: %v", oerr)
		}
	}

	invKind := backend.InvocationPreview
	if strings.EqualFold(kind, "publish") {
		invKind = backend.InvocationPublish
	}
	loadOpts := backend.LoadOptions{
		ProjectID: filepath.Base(rootAbs),
		Kind:      invKind,
		AssetsDir: assetsAbs,
		// The slot binary lives in the release dir itself; hinting
		// exeDir makes load independent of the machine's install
		// root (per-user vs Program Files vs custom).
		ReleaseDir:   cfg.ReleaseDir,
		ReleaseHints: []string{exeDir},
		EditorDir:    egenAbs,
	}
	compileOpts := backend.CompileOptions{
		Mode:     session.ModeFull,
		Manifest: parsed.has["-g"],
		Cache:    store,
		Workers:  cfg.Workers,
		Debug:    parsed.has["-d"],
	}

	if cfg.Mode == ModeShadow {
		return runShadow(cfg, &event, finish, warn, hooks, stockExe, cleaned, cwd, stdout, stderr, outAbs, loadOpts, compileOpts)
	}
	return runEditor(cfg, &event, finish, warn, hooks, stockExe, cleaned, cwd, stdout, stderr, outAbs, loadOpts, compileOpts)
}

// route is the pure kind×mode routing decision (Phase 10
// tour T12): stockReason non-empty delegates to stock with
// that telemetry reason; dangerous marks a publish/build
// invocation answered by our compiler.
type route struct {
	stockReason string
	dangerous   bool
}

// resolveRoute decides kind routing without any I/O:
// publish/build are stock-owned unless dangerous mode is
// unlocked (mode + env/dev-flag consent, or mode + slot-local
// consent); preview/editor kinds proceed unless dangerous
// mode is set but not unlocked.
func resolveRoute(kind string, cfg Config) route {
	dangerousUnlocked := cfg.Mode == ModeDangerous && (cfg.DangerousEnv || cfg.DangerousLocal)
	switch k := strings.ToLower(kind); k {
	case "publish", "build":
		if !dangerousUnlocked {
			return route{stockReason: k + "-direct"}
		}
		return route{dangerous: true}
	case "", "preview", "editor":
		if cfg.Mode == ModeDangerous && !dangerousUnlocked {
			return route{stockReason: "dangerous-not-unlocked"}
		}
		return route{}
	default:
		return route{stockReason: "unsupported-build-kind:" + kind}
	}
}

// modeStockReason returns the stock-delegation reason for a
// mode that does not serve, or "" for serving modes.
func modeStockReason(mode string) string {
	switch mode {
	case ModeOff:
		return "mode-off"
	case ModeShadow, ModeServe, ModeEditor, ModeDangerous:
		return ""
	default:
		return "unsupported-mode:" + mode
	}
}

// runEditor compiles with our backend and publishes into the
// slot output. Any failure falls back to stock (with telemetry):
// an editor build must never be worse than stock.
func runEditor(cfg Config, event *telemetryEvent, finish func(string, string, int) int, warn func(string, ...any),
	hooks Hooks, stockExe string, cleaned []string, cwd string, stdout, stderr io.Writer, outAbs string,
	loadOpts backend.LoadOptions, compileOpts backend.CompileOptions) int {
	fallback := func(reason string) int {
		warn("%s: falling back to stock", reason)
		if stockExe == "" {
			return finish("error", reason+":stock-not-found", 1)
		}
		code := hooks.Stock.Run(stockExe, cleaned, cwd, stdout, stderr)
		return finish("stock-fallback", reason, code)
	}
	in, err := loadVerified(hooks, loadOpts, warn)
	if err != nil {
		return fallback("editor-load-failed:" + err.Error())
	}
	event.Sources = in.SourceCount
	// Publish only a bundle compiled against the snapshot
	// that is still current: the editor regenerates its
	// snapshot around launch/save storms, and a regen
	// landing during compile supersedes the loaded inputs
	// (runtime registration/prefab lookups then miss).
	// One reload+recompile is attempted on post-compile
	// drift; persistent drift falls back to stock.
	for attempt := 0; ; attempt++ {
		start := time.Now()
		vb, cerr := hooks.Compile(in, compileOpts)
		event.EmitMS = time.Since(start).Milliseconds()
		recordCompileOutcome(cfg, event, vb)
		if cerr != nil {
			printDiagnostics(stderr, vb)
			return fallback("editor-compile-failed:" + cerr.Error())
		}
		if verr := verifyEditor(in, loadOpts); verr == nil {
			if err := backend.Publish(outAbs, vb); err != nil {
				return fallback("editor-publish-failed:" + err.Error())
			}
			return finish("ok", cfg.Mode, 0)
		} else if attempt == 1 {
			return fallback("editor-snapshot-drift:" + verr.Error())
		} else {
			warn("editor snapshot drift after compile (%v); reloading inputs", verr)
		}
		in, err = loadVerified(hooks, loadOpts, warn)
		if err != nil {
			return fallback("editor-load-failed:" + err.Error())
		}
		event.Sources = in.SourceCount
	}
}

// runShadow runs stock first (its output is the published one),
// then compiles the same inputs aside and compares canonically.
// Exit code is always stock's: shadow never changes an outcome.
func runShadow(cfg Config, event *telemetryEvent, finish func(string, string, int) int, warn func(string, ...any),
	hooks Hooks, stockExe string, cleaned []string, cwd string, stdout, stderr io.Writer, outAbs string,
	loadOpts backend.LoadOptions, compileOpts backend.CompileOptions) int {
	if stockExe == "" {
		fmt.Fprintf(stderr, "fcwrap: stock compiler not found (shadow needs stock)\n")
		return finish("error", "stock-not-found", 1)
	}
	start := time.Now()
	stockCode := hooks.Stock.Run(stockExe, cleaned, cwd, stdout, stderr)
	event.StockMS = time.Since(start).Milliseconds()
	if stockCode != 0 {
		event.Shadow = "stock-failed"
		return finish("stock-failed", "shadow-stock-failed", stockCode)
	}
	in, err := loadVerified(hooks, loadOpts, warn)
	if err != nil {
		warn("shadow load: %v", err)
		event.Shadow = "emitter-failed"
		return finish("emitter-failed", "shadow-load", 0)
	}
	event.Sources = in.SourceCount
	start = time.Now()
	vb, cerr := hooks.Compile(in, compileOpts)
	event.EmitMS = time.Since(start).Milliseconds()
	recordCompileOutcome(cfg, event, vb)
	if cerr != nil {
		printDiagnostics(stderr, vb)
		warn("shadow compile: %v", cerr)
		event.Shadow = "emitter-failed"
		return finish("emitter-failed", "shadow-compile", 0)
	}
	stockFiles, rerr := readTree(outAbs)
	if rerr != nil {
		warn("shadow read stock tree: %v", rerr)
		event.Shadow = "emitter-failed"
		return finish("emitter-failed", "shadow-read-stock", 0)
	}
	rep := compareShadow(stockFiles, vb, in)
	event.Diffs = rep.TotalDiff()
	event.Sample = sampleDiffs(rep, 16)
	if rep.Equal() {
		event.Shadow = "equal"
		return finish("equal", "shadow", 0)
	}
	event.Shadow = "diff"
	return finish("diff", "shadow", 0)
}

// loadVerified loads inputs and verifies the editor tier
// still matches the loaded generation (V1 snapshot.Verify
// editor scope): the editor regenerates its snapshot
// around launch/save storms, and a compile paired with a
// torn or superseded snapshot produces bundles the runtime
// cannot attach (registration and prefab lookups fail at
// match start). One reload is attempted on drift (storms
// settle); persistent drift errors so the caller falls
// back instead of compiling torn inputs.
//
// Before loading, it waits for the editorGen dir to go
// quiet: a regen storm writes files over several seconds
// around launch/save, and a spawn that reads mid-storm
// pairs with a snapshot the runtime has already superseded
// by match start (live evidence 2026-12-30: editor-kind
// spawn read a transient digest seconds before the regen
// landed, no drift was visible at publish time, and the
// match still kicked). Quiescence is mtime-based: settled
// dirs (the common case) pass immediately.
func loadVerified(hooks Hooks, loadOpts backend.LoadOptions, warn func(string, ...any)) (backend.PreparedInputs, error) {
	waitEditorQuiescent(loadOpts.EditorDir)
	in, err := hooks.LoadInputs(loadOpts)
	if err != nil {
		return in, err
	}
	verr := verifyEditor(in, loadOpts)
	if verr == nil {
		return in, nil
	}
	warn("editor snapshot drift (%v); reloading inputs", verr)
	in2, err2 := hooks.LoadInputs(loadOpts)
	if err2 != nil {
		return in2, err2
	}
	if verr2 := verifyEditor(in2, loadOpts); verr2 != nil {
		return in2, fmt.Errorf("editor snapshot drift after reload: %w", verr2)
	}
	return in2, nil
}

const (
	editorQuietAge      = 1500 * time.Millisecond
	editorQuietPoll     = 200 * time.Millisecond
	editorQuietMaxWait  = 20 * time.Second
	editorQuietMaxFiles = 4096
)

// waitEditorQuiescent blocks until no file in dir has been
// modified within editorQuietAge (bounded by
// editorQuietMaxWait). A missing or empty dir returns
// immediately (the load/verify path reports real errors).
func waitEditorQuiescent(dir string) {
	if dir == "" {
		return
	}
	deadline := time.Now().Add(editorQuietMaxWait)
	for {
		latest, err := newestMtime(dir)
		if err != nil || latest.IsZero() {
			return
		}
		now := time.Now()
		if now.Sub(latest) >= editorQuietAge || now.After(deadline) {
			return
		}
		time.Sleep(editorQuietPoll)
	}
}

func newestMtime(dir string) (time.Time, error) {
	var latest time.Time
	count := 0
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		count++
		if count > editorQuietMaxFiles {
			return fs.SkipAll
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if mt := info.ModTime(); mt.After(latest) {
			latest = mt
		}
		return nil
	})
	return latest, err
}

func verifyEditor(in backend.PreparedInputs, loadOpts backend.LoadOptions) error {
	dir := loadOpts.EditorDir
	if dir == "" {
		dir = filepath.Join(in.Root, "Temp", "UGCLanguage", "editorGen")
	}
	return in.Generation.VerifyEditorDir(dir)
}

// printDiagnostics surfaces compile diagnostics on stderr
// (rule + message, capped) before a stock fallback: telemetry
// only counts them, so without this the editor output would
// show the fallback without ever showing why ours failed.
func printDiagnostics(stderr io.Writer, vb backend.VerifiedBundle) {
	for i, d := range vb.Diagnostics {
		if i >= 16 {
			fmt.Fprintf(stderr, "fcwrap: ... and %d more diagnostic(s)\n", len(vb.Diagnostics)-i)
			return
		}
		loc := ""
		if d.Span.StartLine > 0 && d.Span.Path != "" {
			loc = fmt.Sprintf("%s:%d:%d: ", d.Span.Path, d.Span.StartLine, d.Span.StartCol)
		}
		fmt.Fprintf(stderr, "fcwrap: %s%s: %s\n", loc, d.Rule, d.Message)
	}
}

// recordCompileOutcome stamps the pairing telemetry (Phase 11.5)
// from one finished backend compile: the L3 outcome as a recorded
// fact and the structured error count. Runs on failure too — the
// VerifiedBundle carries diagnostics even when Compile errors.
func recordCompileOutcome(cfg Config, event *telemetryEvent, vb backend.VerifiedBundle) {
	event.Cache = cacheOutcome(cfg, vb)
	event.DiagErrors = len(vb.Validation.Errors)
}

// cacheOutcome folds config + bundle into the telemetry cache
// vocabulary: disabled when the L3 store is off, else the
// bundle's own hit/miss report.
func cacheOutcome(cfg Config, vb backend.VerifiedBundle) string {
	if !cfg.CacheEnabled {
		return "disabled"
	}
	if vb.CacheHit() {
		return "hit"
	}
	return "miss"
}

// compareShadow runs the canonical comparator stock-vs-candidate.
func compareShadow(stockFiles map[string][]byte, vb backend.VerifiedBundle, in backend.PreparedInputs) parity.Report {
	if oracle := vb.ReturnOracle(); oracle != nil {
		return parity.Compare(stockFiles, vb.Files, in.Generation.Editor, oracle)
	}
	return parity.Compare(stockFiles, vb.Files, in.Generation.Editor)
}

func sampleDiffs(rep parity.Report, limit int) []string {
	var out []string
	add := func(prefix string, items []string) {
		for _, s := range items {
			if len(out) >= limit {
				return
			}
			out = append(out, prefix+s)
		}
	}
	add("missing-stock:", rep.MissingStock())
	add("missing-candidate:", rep.MissingCandidate())
	add("assembly:", rep.AssemblyDiffs())
	add("graph:", rep.GraphDiffs())
	add("manifest:", rep.ManifestDiffs())
	return out
}

// readTree loads a directory tree into slash-relative file map.
func readTree(root string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = data
		return nil
	})
	return files, err
}

// resolveStockExe finds the real stock compiler: config, env,
// sibling aliases, then the stock release dir. It never returns
// the wrapper's own path (self-delegation would loop forever).
func resolveStockExe(cfg Config, ownExe string) string {
	ownAbs, _ := filepath.Abs(ownExe)
	candidates := []string{}
	if cfg.StockExe != "" {
		candidates = append(candidates, cfg.StockExe)
	}
	if env := os.Getenv("FC_WRAP_STOCK_EXE"); env != "" {
		candidates = append(candidates, env)
	}
	exeDir := filepath.Dir(ownAbs)
	candidates = append(candidates,
		// Slot installs park the real stock binary beside the
		// wrapper as *.real.exe (crafttool swapInstall backup):
		// when running from the Studio slot, that sibling IS
		// the stock to delegate to.
		filepath.Join(exeDir, "fccompile_external.real.exe"),
		filepath.Join(exeDir, "fccompile.real.exe"),
		filepath.Join(exeDir, "fccompile.stock.exe"),
		filepath.Join(exeDir, "stock-fccompile.exe"),
		// Plain sibling stock in the slot dir (any install root),
		// ahead of guessed standard release paths.
		filepath.Join(exeDir, "fccompile.exe"),
		filepath.Join(releaseDirDefault(cfg, exeDir), "fccompile.exe"),
	)
	for _, c := range candidates {
		abs, err := filepath.Abs(c)
		if err != nil || samePath(abs, ownAbs) {
			continue
		}
		if st, err := os.Stat(abs); err == nil && !st.IsDir() {
			return abs
		}
	}
	return ""
}

// releaseDirDefault mirrors backend's release resolution for
// stock-exe discovery: explicit config > $CRAFTLAND_STOCK_RELEASE
// > $CRAFTLAND_STUDIO_DIR-derived path > the wrapper's own exe
// dir (slot installs live in the release dir at any install
// root) > the first standard install root actually holding a
// stock fccompile.exe. The caller stats the joined candidate
// and rejects the wrapper's own path, so a guessed fallback is
// harmless.
func releaseDirDefault(cfg Config, exeDir string) string {
	if cfg.ReleaseDir != "" {
		return cfg.ReleaseDir
	}
	if env := os.Getenv("CRAFTLAND_STOCK_RELEASE"); env != "" {
		return env
	}
	if studio := os.Getenv("CRAFTLAND_STUDIO_DIR"); studio != "" {
		return filepath.Join(studio, "resources", "LocalData", "Utilities", "UGCLanguage", "release")
	}
	if exeDir != "" {
		if st, err := os.Stat(filepath.Join(exeDir, "fccompile.exe")); err == nil && !st.IsDir() {
			return exeDir
		}
	}
	for _, d := range standardReleaseRoots() {
		if st, err := os.Stat(filepath.Join(d, "fccompile.exe")); err == nil && !st.IsDir() {
			return d
		}
	}
	return exeDir
}

// standardReleaseRoots lists the stock release dir under each
// standard Studio install root (per-user LocalAppData, Program
// Files, Program Files (x86)), mirroring backend's candidates.
func standardReleaseRoots() []string {
	rel := filepath.Join("resources", "LocalData", "Utilities", "UGCLanguage", "release")
	dirs := []string{}
	seen := map[string]bool{}
	add := func(d string) {
		key := strings.ToLower(filepath.Clean(d))
		if d != "" && !seen[key] {
			seen[key] = true
			dirs = append(dirs, d)
		}
	}
	if cache, err := os.UserCacheDir(); err == nil {
		add(filepath.Join(cache, "Programs", "Craftland Studio", rel))
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if root := os.Getenv(env); root != "" {
			add(filepath.Join(root, "Craftland Studio", rel))
		}
	}
	return dirs
}

// projectAllowed: empty allowlist allows everything; entries
// match by basename (case-insensitive) or absolute path.
func projectAllowed(allowlist []string, rootAbs, cwd string) bool {
	if len(allowlist) == 0 {
		return true
	}
	for _, entry := range allowlist {
		e := strings.TrimSpace(entry)
		if e == "" {
			continue
		}
		if e == "*" {
			return true
		}
		if strings.EqualFold(filepath.Base(rootAbs), e) {
			return true
		}
		if samePath(resolvePath(cwd, e), rootAbs) {
			return true
		}
	}
	return false
}

func resolvePath(cwd, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(cwd, p))
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
