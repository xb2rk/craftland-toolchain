package fcwrap

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"craftland/compiler/backend"
	"craftland/compiler/cache"
	"craftland/compiler/contract"
)

// Compiler is the narrow backend surface the wrapper needs. Tests inject a
// fake implementation; production uses the public compiler backend.
type Compiler interface {
	LoadInputs(ctx context.Context, opts backend.LoadOptions) (contract.PreparedInputs, error)
	Name() string
	Version() string
	Dialect() string
	Compile(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions) (contract.VerifiedBundle, error)
}

// StockRunner executes the real stock compiler for direct and fallback paths.
type StockRunner interface {
	Run(ctx context.Context, exe string, args []string, dir string, stdout, stderr io.Writer) int
}

// Config overrides runtime dependencies. Zero fields use production defaults.
type Config struct {
	Args           []string
	Cwd            string
	ExeDir         string
	Getenv         func(string) string
	Stdout         io.Writer
	Stderr         io.Writer
	StockPath      string
	CacheRoot      string
	TelemetryPath  string
	Workers        int
	LockTimeout    time.Duration
	LockStaleAfter time.Duration
	LockPoll       time.Duration
	Compiler       Compiler
	Runner         StockRunner
	Now            func() time.Time
}

type defaultCompiler struct {
	backend *backend.Backend
}

func newDefaultCompiler() *defaultCompiler {
	return &defaultCompiler{backend: backend.New()}
}

func (d *defaultCompiler) LoadInputs(ctx context.Context, opts backend.LoadOptions) (contract.PreparedInputs, error) {
	return backend.LoadInputs(ctx, opts)
}
func (d *defaultCompiler) Name() string    { return d.backend.Name() }
func (d *defaultCompiler) Version() string { return d.backend.Version() }
func (d *defaultCompiler) Dialect() string { return d.backend.Dialect() }
func (d *defaultCompiler) Compile(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions) (contract.VerifiedBundle, error) {
	return d.backend.Compile(ctx, in, opts)
}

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
	case "", "preview", "editor":
		kind = contract.InvocationPreview
		event.Kind = string(kind)
	default:
		return runStock("stock-direct", "unsupported-build-kind:"+rawKind)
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

	lockPath := filepath.Join(cacheRoot, "locks", lockNameForPath(rootAbs))
	lockTimeout := cfg.LockTimeout
	if lockTimeout == 0 {
		lockTimeout = 10 * time.Minute
	}
	staleAfter := cfg.LockStaleAfter
	if staleAfter == 0 {
		staleAfter = 30 * time.Minute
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

	lock, err := acquireProjectLock(ctx, lockPath, lockTimeout, staleAfter, cfg.LockPoll)
	if err != nil {
		fmt.Fprintf(cfg.Stderr, "fcwrap: project lock: %v\n", err)
		return finish("error", "lock:"+err.Error(), 1)
	}
	defer lock.Release()
	profileMark("lock")

	in, err := cfg.Compiler.LoadInputs(ctx, backend.LoadOptions{
		ProjectID:           filepath.Base(rootAbs),
		Kind:                kind,
		Root:                rootAbs,
		AssetsDir:           assetsAbs,
		EditorGenDir:        egenAbs,
		CompilerPath:        stock,
		ToolchainDir:        filepath.Dir(stock),
		Debug:               parsed.has["-d"],
		DialectProfilesPath: resolveOptionalPath(cwd, cfg.Getenv("FC_WRAPPER_DIALECT_PROFILES")),
		DialectID:           strings.TrimSpace(cfg.Getenv("FC_WRAPPER_DIALECT_ID")),
	})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			fmt.Fprintf(cfg.Stderr, "fcwrap: %v\n", err)
			return finish("error", "canceled:"+ctxErr.Error(), 1)
		}
		return runStock("stock-fallback", "snapshot:"+err.Error())
	}
	profileMark("loadInputs")
	identity := in.Identity(cfg.Compiler.Name(), cfg.Compiler.Version(), contract.ValidatorVersion)
	event.IdentityKey = identity.Key
	event.Producer = identity.Producer
	event.ProducerVersion = identity.ProducerVersion

	store, storeErr := cache.Open(cacheRoot)
	if storeErr != nil {
		addWarning("cache-open:" + storeErr.Error())
		store = nil
	}
	if store != nil {
		bundle, hit, cacheErr := store.Get(identity)
		profileMark("cacheGet")
		if cacheErr != nil {
			addWarning(cacheErr.Error())
		}
		if hit {
			if err := writeBundleAtomic(outAbs, bundle.Files); err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					fmt.Fprintf(cfg.Stderr, "fcwrap: %v\n", err)
					return finish("error", "canceled:"+ctxErr.Error(), 1)
				}
				return runStock("stock-fallback", "output:"+err.Error())
			}
			profileMark("writeOutput")
			event.CacheHit = true
			event.Files = len(bundle.Files)
			event.Bytes = bundleByteSize(bundle.Files)
			return finish("emitter-cache-hit", "", 0)
		}
	}

	workers := cfg.Workers
	if workers <= 0 {
		if raw := cfg.Getenv("FC_WRAPPER_WORKERS"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				workers = n
			}
		}
	}
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
		if workers < 1 {
			workers = 1
		}
		if workers > 4 {
			workers = 4
		}
	}
	bundle, err := cfg.Compiler.Compile(ctx, in, contract.CompileOptions{Workers: workers, ParseCacheDir: filepath.Join(cacheRoot, "l1")})
	profileMark("compile")
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			fmt.Fprintf(cfg.Stderr, "fcwrap: %v\n", err)
			return finish("error", "canceled:"+ctxErr.Error(), 1)
		}
		event.Diagnostics = len(bundle.Diagnostics)
		v := bundle.Validation
		event.Validation = &v
		return runStock("stock-fallback", "compile:"+err.Error())
	}
	if !bundle.Validation.Valid || bundle.Identity != identity {
		return runStock("stock-fallback", "validation-failed")
	}
	if store != nil {
		if err := store.Put(bundle); err != nil {
			addWarning("cache-put:" + err.Error())
		}
		profileMark("cachePut")
	}
	if err := writeBundleAtomic(outAbs, bundle.Files); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			fmt.Fprintf(cfg.Stderr, "fcwrap: %v\n", err)
			return finish("error", "canceled:"+ctxErr.Error(), 1)
		}
		return runStock("stock-fallback", "output:"+err.Error())
	}
	profileMark("writeOutput")
	event.Files = len(bundle.Files)
	event.Bytes = bundleByteSize(bundle.Files)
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

func findStockCompiler(exeDir string) string {
	for _, name := range []string{"fccompile_external.real.exe", "fccompile_external_OB56.exe", "fccompile.exe"} {
		path := filepath.Join(exeDir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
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
		if isLowerHex8(hashPart) {
			return filepath.Join(exeDir, name)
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
