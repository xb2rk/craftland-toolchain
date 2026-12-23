package studiowrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"craftland/compiler/backend"
	"craftland/compiler/cache"
	"craftland/compiler/contract"
)

// Compiler is the narrow backend surface the wrapper needs. Tests inject a
// fake implementation; production uses the public compiler backend.
type Compiler interface {
	LoadSession(ctx context.Context, opts backend.LoadOptions) (Session, error)
	Name() string
	Version() string
	Dialect() string
}

// Session is a pinned compile context loaded once per invocation. The
// concrete backend.Session harvests the toolchain/EditorGen at load
// time so Compile never re-reads them (see backend.Session godoc for
// why skipping re-verification is safe under the project lock).
type Session interface {
	Inputs() contract.PreparedInputs
	Compile(ctx context.Context, opts contract.CompileOptions) (contract.VerifiedBundle, error)
}

type paritySession interface {
	CompileForParity(ctx context.Context, opts contract.CompileOptions) (contract.VerifiedBundle, *backend.ParitySourceIndex, error)
}

// StockRunner executes the real stock compiler for direct and fallback paths.
type StockRunner interface {
	Run(ctx context.Context, exe string, args []string, dir string, stdout, stderr io.Writer) int
}

// Config overrides runtime dependencies. Zero fields use production defaults.
type Config struct {
	Args          []string
	Cwd           string
	ExeDir        string
	Getenv        func(string) string
	Stdout        io.Writer
	Stderr        io.Writer
	StockPath     string
	CacheRoot     string
	TelemetryPath string
	Workers       int
	LockTimeout   time.Duration
	LockPoll      time.Duration
	Compiler      Compiler
	Runner        StockRunner
	Now           func() time.Time
	// Compare compares a stock output directory with emitter bundle files at
	// the canonical level. Zero uses the compiler's canonical comparator.
	Compare func(backend.ParityRequest) (backend.ParityReport, error)
}

type defaultCompiler struct {
	backend *backend.Backend
}

func newDefaultCompiler() *defaultCompiler {
	return &defaultCompiler{backend: backend.New()}
}

func (d *defaultCompiler) LoadSession(ctx context.Context, opts backend.LoadOptions) (Session, error) {
	return backend.LoadSession(ctx, opts)
}
func (d *defaultCompiler) Name() string    { return d.backend.Name() }
func (d *defaultCompiler) Version() string { return d.backend.Version() }
func (d *defaultCompiler) Dialect() string { return d.backend.Dialect() }

type execRunner struct{}

func (execRunner) Run(ctx context.Context, exe string, args []string, dir string, stdout, stderr io.Writer) int {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = dir
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Stdin = os.Stdin
	err := cmd.Run()
	if err == nil {
		return 0
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		return exitErr.ExitCode()
	}
	fmt.Fprintf(stderr, "fcwrap: stock compiler: %v\n", err)
	return 1
}

type emitterError struct {
	stage  string
	err    error
	bundle contract.VerifiedBundle
}

func (e *emitterError) Error() string { return e.err.Error() }
func (e *emitterError) Unwrap() error { return e.err }

type emitterRun struct {
	bundle      contract.VerifiedBundle
	identity    contract.BundleIdentity
	cacheHit    bool
	parityIndex *backend.ParitySourceIndex
}

// runEmitterBundle returns a verified cache/compile result for the prepared
// generation. The caller decides whether to publish or compare its files.
func runEmitterBundle(ctx context.Context, cfg Config, session Session, opts contract.CompileOptions, store *cache.Store, shadow bool,
	profileMark func(string), addWarning func(string)) (emitterRun, error) {
	var res emitterRun
	in := session.Inputs()
	res.identity = in.Identity(cfg.Compiler.Name(), cfg.Compiler.Version(), contract.ValidatorVersion)
	if store != nil {
		bundle, hit, cacheErr := store.Get(res.identity)
		profileMark("cacheGet")
		if cacheErr != nil {
			addWarning(cacheErr.Error())
		}
		if hit {
			res.bundle = bundle
			res.cacheHit = true
			return res, nil
		}
	}
	var bundle contract.VerifiedBundle
	var err error
	if ps, ok := session.(paritySession); shadow && ok {
		bundle, res.parityIndex, err = ps.CompileForParity(ctx, opts)
	} else {
		bundle, err = session.Compile(ctx, opts)
	}
	profileMark("compile")
	if err != nil {
		res.bundle = bundle
		return res, &emitterError{stage: "compile", err: err, bundle: bundle}
	}
	if !bundle.Validation.Valid || bundle.Identity != res.identity {
		res.bundle = bundle
		return res, &emitterError{stage: "validation", err: fmt.Errorf("validation-failed"), bundle: bundle}
	}
	if store != nil {
		if err := store.Put(bundle); err != nil {
			addWarning("cache-put:" + err.Error())
		}
		profileMark("cachePut")
	}
	res.bundle = bundle
	return res, nil
}

// Main is the command entry point using process defaults.
func Main(args []string, stdout, stderr io.Writer) int {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "fcwrap: %v\n", err)
		return 1
	}
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	return Run(context.Background(), Config{
		Args: args, Cwd: cwd, ExeDir: exeDir, Stdout: stdout, Stderr: stderr,
	})
}

// Run executes one Studio compiler invocation. Preview invocations try the
// emitter and L3 cache; Publish, delegated flags, unsupported invocations
// and emitter errors fall back to the stock compiler directly.
func Run(ctx context.Context, cfg Config) int {
	if cfg.Cwd == "" {
		cfg.Cwd, _ = os.Getwd()
	}
	if cfg.ExeDir == "" {
		if exe, err := os.Executable(); err == nil {
			cfg.ExeDir = filepath.Dir(exe)
		}
	}
	if cfg.Getenv == nil {
		cfg.Getenv = os.Getenv
	}
	if cfg.Stdout == nil {
		cfg.Stdout = os.Stdout
	}
	if cfg.Stderr == nil {
		cfg.Stderr = os.Stderr
	}
	if cfg.Compiler == nil {
		cfg.Compiler = newDefaultCompiler()
	}
	if cfg.Runner == nil {
		cfg.Runner = execRunner{}
	}
	if cfg.Compare == nil {
		cfg.Compare = backend.CompareOutputs
	}

	start := time.Now()
	cwd := cfg.Cwd
	parsed := parseInvocation(cfg.Args)
	rawKind := cfg.Getenv("FCC_BUILD_KIND")
	event := telemetryEvent{
		Time:   nowString(cfg.Now),
		Kind:   rawKind,
		Exit:   1,
		Reason: "",
	}

	cacheRoot := cfg.CacheRoot
	if parsed.devCache != "" {
		cacheRoot = parsed.devCache
	}
	if cacheRoot == "" {
		cacheRoot = cfg.Getenv("FC_CACHE_DIR")
	}
	if cacheRoot == "" {
		if dir, err := os.UserCacheDir(); err == nil && dir != "" {
			cacheRoot = filepath.Join(dir, "craftland-toolchain", "cache")
		} else {
			cacheRoot = filepath.Join(cfg.ExeDir, ".fc-cache")
		}
	}
	if !filepath.IsAbs(cacheRoot) {
		cacheRoot = filepath.Join(cwd, filepath.FromSlash(cacheRoot))
	}
	cacheRoot = filepath.Clean(cacheRoot)
	telemetryPath := cfg.TelemetryPath
	if telemetryPath == "" {
		telemetryPath = cfg.Getenv("FC_WRAPPER_TELEMETRY")
	}
	if telemetryPath == "" {
		telemetryPath = filepath.Join(cacheRoot, "telemetry.jsonl")
	} else if !filepath.IsAbs(telemetryPath) {
		telemetryPath = filepath.Join(cwd, filepath.FromSlash(telemetryPath))
	}

	stock := cfg.StockPath
	if stock == "" {
		stock = cfg.Getenv("FC_WRAPPER_STOCK")
	}
	if stock != "" && !filepath.IsAbs(stock) {
		stock = filepath.Join(cwd, filepath.FromSlash(stock))
	}
	if stock == "" {
		stock = findStockCompiler(cfg.ExeDir)
	}

	finish := func(route, reason string, exit int) int {
		event.Route = route
		event.Reason = shortReason(reason)
		event.Exit = exit
		event.ElapsedMS = time.Since(start).Milliseconds()
		_ = appendTelemetry(telemetryPath, event)
		return exit
	}
	runStock := func(route, reason string) int {
		if stock == "" {
			fmt.Fprintln(cfg.Stderr, "fcwrap: stock compiler not found beside wrapper")
			return finish("error", "stock-not-found", 1)
		}
		code := cfg.Runner.Run(ctx, stock, append([]string(nil), parsed.args...), cwd, cfg.Stdout, cfg.Stderr)
		return finish(route, reason, code)
	}
	addWarning := func(w string) {
		if w == "" {
			return
		}
		if event.Warning == "" {
			event.Warning = w
		} else {
			event.Warning += "; " + w
		}
	}

	if parsed.delegateReason != "" {
		return runStock("stock-direct", parsed.delegateReason)
	}

	var kind contract.InvocationKind
	switch rawKind {
	case "publish":
		event.Kind = string(contract.InvocationPublish)
		return runStock("stock-direct", "publish-direct")
	case "build":
		return runStock("stock-direct", "build-direct")
	case "", "preview", "editor":
		kind = contract.InvocationPreview
		event.Kind = string(kind)
	default:
		return runStock("stock-direct", "unsupported-build-kind:"+rawKind)
	}

	mode, modeReason := resolveMode(cfg.Getenv("FC_WRAPPER_MODE"), cfg.Getenv("FC_WRAPPER_ROLLBACK"))
	if mode == "" {
		event.Mode = strings.TrimSpace(cfg.Getenv("FC_WRAPPER_MODE"))
		return runStock("stock-direct", modeReason)
	}
	event.Mode = mode
	if mode == "off" {
		return runStock("stock-direct", modeReason)
	}

	assetsAbs := resolvePath(cwd, parsed.values["-i"])
	outAbs := resolvePath(cwd, parsed.values["-o"])
	egenAbs := resolvePath(cwd, parsed.values["-e"])
	symbolAbs := resolvePath(cwd, parsed.values["-s"])
	if info, err := os.Stat(symbolAbs); err == nil && info.IsDir() {
		symbolAbs = filepath.Join(symbolAbs, "EditorGenSymbol.json")
	}
	if !sameLocalPath(symbolAbs, filepath.Join(egenAbs, "EditorGenSymbol.json")) {
		return runStock("stock-fallback", "unsupported-symbol-path")
	}
	rootAbs := filepath.Dir(assetsAbs)
	if !projectAllowed(cfg.Getenv("FC_WRAPPER_ALLOWLIST"), rootAbs, cwd) {
		return runStock("stock-direct", "not-allowlisted")
	}

	lockPath := filepath.Join(cacheRoot, "locks", lockNameForPath(rootAbs))
	lockTimeout := cfg.LockTimeout
	if lockTimeout == 0 {
		lockTimeout = 10 * time.Minute
	}
	profileOn := cfg.Getenv("FC_WRAPPER_PROFILE") != ""
	profileStart := time.Now()
	profileLast := profileStart
	profileMark := func(stage string) {
		if !profileOn {
			return
		}
		now := time.Now()
		fmt.Fprintf(cfg.Stderr, "fcwrap-profile %s %.1fms\n", stage, float64(now.Sub(profileLast))/float64(time.Millisecond))
		profileLast = now
	}

	lock, err := acquireProjectLock(ctx, lockPath, lockTimeout, cfg.LockPoll)
	if err != nil {
		fmt.Fprintf(cfg.Stderr, "fcwrap: project lock: %v\n", err)
		return finish("error", "lock:"+err.Error(), 1)
	}
	defer lock.Release()
	profileMark("lock")

	store, storeErr := cache.Open(cacheRoot)
	if storeErr != nil {
		addWarning("cache-open:" + storeErr.Error())
		store = nil
	}

	loadOptions := backend.LoadOptions{
		ProjectID: filepath.Base(rootAbs), Kind: kind, Root: rootAbs, AssetsDir: assetsAbs, EditorGenDir: egenAbs,
		CompilerPath: stock, ToolchainDir: filepath.Dir(stock), Debug: parsed.has["-d"],
		DialectProfilesPath: resolveOptionalPath(cwd, cfg.Getenv("FC_WRAPPER_DIALECT_PROFILES")),
		DialectID:           strings.TrimSpace(cfg.Getenv("FC_WRAPPER_DIALECT_ID")),
		CacheDir:            filepath.Join(cacheRoot, "v2", "inc"),
	}
	compileOptions := contract.CompileOptions{Workers: resolveWorkers(cfg, parsed.devWorkers), CacheDir: filepath.Join(cacheRoot, "v2", "inc")}
	if mode == "shadow" {
		if stock == "" {
			fmt.Fprintln(cfg.Stderr, "fcwrap: stock compiler not found beside wrapper")
			return finish("error", "stock-not-found", 1)
		}
		shadow := newShadowEvent(cfg, mode, rootAbs, 0)
		shadowLog := shadowLogPath(cfg, cwd, cacheRoot)
		session, loadErr := cfg.Compiler.LoadSession(ctx, loadOptions)
		var in contract.PreparedInputs
		if session != nil {
			in = session.Inputs()
		}
		profileMark("loadInputs")
		stockStart := time.Now()
		stockCode := cfg.Runner.Run(ctx, stock, append([]string(nil), parsed.args...), cwd, cfg.Stdout, cfg.Stderr)
		shadow.StockMS = time.Since(stockStart).Milliseconds()
		profileMark("stock")
		shadow.ExitCode = stockCode
		if stockCode != 0 {
			shadow.Status = "stock-failed"
			if err := appendShadowLog(shadowLog, shadow); err != nil {
				addWarning("shadow-log:" + err.Error())
			}
			event.ShadowStatus = shadow.Status
			return finish("shadow-stock", "stock-failed", stockCode)
		}
		emitterStart := time.Now()
		var res emitterRun
		var emitterErr error
		if loadErr != nil {
			emitterErr = &emitterError{stage: "snapshot", err: loadErr}
		} else {
			res, emitterErr = runEmitterBundle(ctx, cfg, session, compileOptions, store, true, profileMark, addWarning)
		}
		shadow.EmitterMS = time.Since(emitterStart).Milliseconds()
		if res.identity.Key != "" {
			shadow.IdentityKey = res.identity.Key
			event.IdentityKey = res.identity.Key
			event.Producer = res.identity.Producer
			event.ProducerVersion = res.identity.ProducerVersion
			event.SourcesDigest = res.identity.SourcesDigest
			event.EditorGenDigest = res.identity.EditorGenDigest
			event.EditorGenRawDigest = res.identity.EditorGenRawDigest
			event.EditorStable = res.identity.EditorStable
			event.EditorVolatile = res.identity.EditorVolatile
			event.SourceCount = res.identity.SourceCount
			event.EditorGenCount = res.identity.EditorGenFileCount
			event.Debug = res.identity.Debug
			event.Optimize = res.identity.Optimize
			event.IdentityChanged = identityDiff(cacheRoot, res.identity)
		}
		if emitterErr != nil {
			shadow.Status = "emitter-error"
			shadow.CacheHit = res.cacheHit
			shadow.Error = shortReason(emitterErr.Error())
			if err := appendShadowLog(shadowLog, shadow); err != nil {
				addWarning("shadow-log:" + err.Error())
			}
			addWarning("shadow:" + emitterErr.Error())
			event.ShadowStatus = shadow.Status
			if ee, ok := emitterErr.(*emitterError); ok && ee.stage == "compile" {
				event.Diagnostics = len(ee.bundle.Diagnostics)
				v := ee.bundle.Validation
				event.Validation = &v
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				fmt.Fprintf(cfg.Stderr, "fcwrap: %v\n", ctxErr)
			}
			return finish("shadow-stock", "shadow-emitter-error", stockCode)
		}
		shadow.CacheHit = res.cacheHit
		event.CacheHit = res.cacheHit
		event.Files = len(res.bundle.Files)
		event.Bytes = bundleByteSize(res.bundle.Files)
		compareStart := time.Now()
		report, compareErr := cfg.Compare(backend.ParityRequest{
			AssetsDir:     assetsAbs,
			EditorGenDir:  egenAbs,
			CompilerPath:  stock,
			ToolchainDir:  filepath.Dir(stock),
			StockDir:      outAbs,
			EmitterFiles:  res.bundle.Files,
			Debug:         res.identity.Debug,
			Inputs:        &in,
			SourceIndex:   res.parityIndex,
			SourceOptions: compileOptions,
		})
		shadow.CompareMS = time.Since(compareStart).Milliseconds()
		profileMark("compare")
		if compareErr == nil {
			after, err := cfg.Compiler.LoadSession(ctx, loadOptions)
			profileMark("verifyShadowInputs")
			if err != nil {
				compareErr = fmt.Errorf("recheck shadow generation: %w", err)
			} else if after.Inputs().Identity(cfg.Compiler.Name(), cfg.Compiler.Version(), contract.ValidatorVersion) != res.identity {
				compareErr = fmt.Errorf("shadow generation changed while stock and candidate were running")
			}
		}
		if compareErr != nil {
			shadow.Status = "compare-error"
			shadow.Error = shortReason(compareErr.Error())
			if err := appendShadowLog(shadowLog, shadow); err != nil {
				addWarning("shadow-log:" + err.Error())
			}
			addWarning("shadow-compare:" + compareErr.Error())
			event.ShadowStatus = shadow.Status
			return finish("shadow-stock", "shadow-compare-error", stockCode)
		}
		shadow.Status = shadowStatus(report)
		shadow.SourceIndexReused = res.parityIndex != nil
		shadow.Diff = newShadowDiff(report)
		if err := appendShadowLog(shadowLog, shadow); err != nil {
			addWarning("shadow-log:" + err.Error())
		}
		event.ShadowStatus = shadow.Status
		event.ShadowEqual = report.Equal()
		event.ShadowDiff = report.TotalDiff()
		return finish("shadow-stock", "shadow-"+shadow.Status, stockCode)
	}

	// Fast identity: stat fingerprint match + stored identity means
	// the last full load's L3 entry is still valid — serve it without
	// loading the snapshot at all. Any doubt (no manifest, fingerprint
	// mismatch, producer drift, cache miss) falls through to the
	// full load below.
	fastEnabled := cfg.Getenv("FC_FAST_IDENTITY") != "off"
	fastFP := ""
	manifestFile := ""
	if fastEnabled && store != nil {
		if fp, ferr := fastFingerprint(ctx, assetsAbs, egenAbs, stock, filepath.Dir(stock)); ferr == nil {
			fastFP = fp
			manifestFile = fastManifestPath(cacheRoot, fastProjectKey(rootAbs, assetsAbs, egenAbs, stock))
			if m, ok := readFastManifest(manifestFile); ok && m.Fingerprint == fp &&
				m.Identity.Producer == cfg.Compiler.Name() && m.Identity.ProducerVersion == cfg.Compiler.Version() {
				if bundle, hit, gerr := store.Get(m.Identity); gerr == nil && hit {
					srcDir, _ := store.EntryFilesDir(m.Identity)
					allowLink := !envTruthy(cfg.Getenv("FC_NO_HARDLINK"))
					if werr := writeBundleAtomicFromCache(outAbs, bundle.Files, srcDir, allowLink); werr == nil {
						profileMark("fastIdentityHit")
						event.IdentityKey = m.Identity.Key
						event.Producer = m.Identity.Producer
						event.ProducerVersion = m.Identity.ProducerVersion
						event.SourcesDigest = m.Identity.SourcesDigest
						event.EditorGenDigest = m.Identity.EditorGenDigest
						event.EditorGenRawDigest = m.Identity.EditorGenRawDigest
						event.EditorStable = m.Identity.EditorStable
						event.EditorVolatile = m.Identity.EditorVolatile
						event.SourceCount = m.Identity.SourceCount
						event.EditorGenCount = m.Identity.EditorGenFileCount
						event.Debug = m.Identity.Debug
						event.Optimize = m.Identity.Optimize
						event.CacheHit = true
						event.Files = len(bundle.Files)
						event.Bytes = bundleByteSize(bundle.Files)
						return finish("emitter-cache-hit", "fast-identity", 0)
					}
				}
			}
		}
	}

	session, err := cfg.Compiler.LoadSession(ctx, loadOptions)
	profileMark("loadInputs")
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			fmt.Fprintf(cfg.Stderr, "fcwrap: %v\n", ctxErr)
			return finish("error", "canceled:"+ctxErr.Error(), 1)
		}
		return runStock("stock-fallback", "snapshot:"+err.Error())
	}
	res, err := runEmitterBundle(ctx, cfg, session, compileOptions, store, false, profileMark, addWarning)
	if res.identity.Key != "" {
		event.IdentityKey = res.identity.Key
		event.Producer = res.identity.Producer
		event.ProducerVersion = res.identity.ProducerVersion
		event.SourcesDigest = res.identity.SourcesDigest
		event.EditorGenDigest = res.identity.EditorGenDigest
		event.EditorGenRawDigest = res.identity.EditorGenRawDigest
		event.EditorStable = res.identity.EditorStable
		event.EditorVolatile = res.identity.EditorVolatile
		event.SourceCount = res.identity.SourceCount
		event.EditorGenCount = res.identity.EditorGenFileCount
		event.Debug = res.identity.Debug
		event.Optimize = res.identity.Optimize
		event.IdentityChanged = identityDiff(cacheRoot, res.identity)
	}
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			fmt.Fprintf(cfg.Stderr, "fcwrap: %v\n", err)
			return finish("error", "canceled:"+ctxErr.Error(), 1)
		}
		stage := "compile"
		if ee, ok := err.(*emitterError); ok {
			stage = ee.stage
		}
		switch stage {
		case "validation":
			return runStock("stock-fallback", "validation-failed")
		default:
			event.Diagnostics = len(res.bundle.Diagnostics)
			v := res.bundle.Validation
			event.Validation = &v
			return runStock("stock-fallback", "compile:"+err.Error())
		}
	}
	// Refresh the fast-identity manifest from this verified full load
	// so the next unchanged Preview can skip loading entirely.
	if fastFP != "" && manifestFile != "" && res.identity.Key != "" {
		if werr := writeFastManifest(manifestFile, fastManifest{Fingerprint: fastFP, Identity: res.identity}); werr != nil {
			addWarning("fastid-write:" + werr.Error())
		}
	}
	if res.cacheHit {
		// Hardlink from the L3 entry instead of copying bytes: the
		// entry stays verify-on-read, so even a later in-place
		// truncate of the output is detected as corruption, not
		// silently served (pinned by cache hardlink test).
		srcDir := ""
		if store != nil {
			srcDir, _ = store.EntryFilesDir(res.bundle.Identity)
		}
		allowLink := !envTruthy(cfg.Getenv("FC_NO_HARDLINK"))
		if err := writeBundleAtomicFromCache(outAbs, res.bundle.Files, srcDir, allowLink); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				fmt.Fprintf(cfg.Stderr, "fcwrap: %v\n", err)
				return finish("error", "canceled:"+ctxErr.Error(), 1)
			}
			return runStock("stock-fallback", "output:"+err.Error())
		}
		profileMark("writeOutput")
		event.CacheHit = true
		event.Files = len(res.bundle.Files)
		event.Bytes = bundleByteSize(res.bundle.Files)
		return finish("emitter-cache-hit", "", 0)
	}
	if err := writeBundleAtomic(outAbs, res.bundle.Files); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			fmt.Fprintf(cfg.Stderr, "fcwrap: %v\n", err)
			return finish("error", "canceled:"+ctxErr.Error(), 1)
		}
		return runStock("stock-fallback", "output:"+err.Error())
	}
	profileMark("writeOutput")
	event.Files = len(res.bundle.Files)
	event.Bytes = bundleByteSize(res.bundle.Files)
	return finish("emitter-compile", "", 0)
}

func resolvePath(cwd, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(cwd, filepath.FromSlash(p))
}

func resolveOptionalPath(cwd, p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return resolvePath(cwd, p)
}

func sameLocalPath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA == nil && errB == nil {
		return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func fileSHA256Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func findStockCompiler(exeDir string) string {
	// Never delegate to ourselves: after a multi-name install the
	// sibling slot files (fccompile.exe, fccompile_external_OB56.exe)
	// may be this same binary, so candidates matching the running
	// executable's hash are skipped.
	ownHash := ""
	if own, err := os.Executable(); err == nil {
		ownHash, _ = fileSHA256Hex(own)
	}
	isSelf := func(path string) bool {
		if ownHash == "" {
			return false
		}
		h, err := fileSHA256Hex(path)
		return err == nil && h == ownHash
	}
	// Prefer known stock backups (created by crafttool install), then
	// the original slot names, then any hashed/original-named backup.
	for _, name := range []string{
		"fccompile_external.real.exe",
		"fccompile_external_OB56.real.exe",
		"fccompile.real.exe",
		"fccompile_external_OB56.exe",
		"fccompile.exe",
	} {
		path := filepath.Join(exeDir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() && !isSelf(path) {
			return path
		}
	}
	entries, err := os.ReadDir(exeDir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || len(name) != len("fccompile_external_")+8+len(".exe") ||
			!strings.HasPrefix(name, "fccompile_external_") || !strings.HasSuffix(name, ".exe") {
			continue
		}
		hashPart := name[len("fccompile_external_") : len("fccompile_external_")+8]
		candidate := filepath.Join(exeDir, name)
		if isLowerHex8(hashPart) && !isSelf(candidate) {
			return candidate
		}
	}
	// Last resort: any non-self *.real.exe backup.
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".real.exe") {
			continue
		}
		candidate := filepath.Join(exeDir, name)
		if !isSelf(candidate) {
			return candidate
		}
	}
	return ""
}

func isLowerHex8(s string) bool {
	if len(s) != 8 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func shortReason(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	if len(s) > 512 {
		s = s[:512]
	}
	return s
}
