// Command fccompile is the unified compiler binary (dev CLI +
// Studio slot wrapper): invoked with
// dev flags it compiles via backend and publishes atomically;
// invoked with stock slot argv, under a slot binary name
// (fccompile_*), or via the explicit "wrap" subcommand it
// runs the studiowrap routing (stock/shadow/serve) instead,
// indistinguishable from stock including -ver/-h delegation.
// Slot detection is isSlotInvocation below. The cache admin
// subcommand (`cache stats|purge`) shares the same binary.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/session"
	"craftland/compiler/internal/studiowrap"
)

var errCompileFailed = errors.New("compile failed")

func main() {
	// Short-lived batch compiler over multi-hundred-MB
	// source trees: allocation volume dominates GC cost
	// (PVZ profile: GC ~25% CPU at the default 100 goal).
	// Raise the heap goal unless the user pinned GOGC.
	// Measured: -10% wall on PVZ full compile at 400.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(400)
	}
	os.Exit(run(os.Args[0], os.Args[1:], os.Stdout, os.Stderr))
}

// stripTestArg consumes the stock dispatcher token:
// `fc test -i ... -o ...` compiles then runs the stock
// test runner (fctest.exe beside this binary) over the
// bundle — see compileAll's testMode tail.
func stripTestArg(args []string) ([]string, bool) {
	if len(args) > 0 && args[0] == "test" {
		return args[1:], true
	}
	return args, false
}

func run(argv0 string, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "wrap" {
		return runWrap(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "cache" {
		return runCache(args[1:], stdout, stderr)
	}
	args, testMode := stripTestArg(args)
	if isSlotInvocation(argv0, args) {
		return runWrap(args, stdout, stderr)
	}
	flags := flag.NewFlagSet("fccompile", flag.ContinueOnError)
	flags.SetOutput(stderr)
	assetsDir := flags.String("i", "", "project Assets directory (required)")
	outDir := flags.String("o", "", "output directory for the compiled bundle (required)")
	releaseDir := flags.String("release", "", "stock release dir holding BuiltinSymbol.json and *.fcc libs (default $CRAFTLAND_STOCK_RELEASE, this binary's own directory, or a standard Craftland Studio install)")
	editorDir := flags.String("editor", "", "editorGen dir (default <project>/Temp/UGCLanguage/editorGen when present)")
	mirrorSHA := flags.String("mirror-sha", "", "expected SHA-256 of BuiltinSymbol.json (optional pin)")
	editorSHA := flags.String("editor-sha", "", "expected SHA-256 of EditorGenSymbol.json (optional pin)")
	noGenerateEditor := flags.Bool("no-generate-editor", false, "do not generate the editorGen tier headlessly when no on-disk snapshot exists")
	editorDesc := flags.String("editor-desc", "", "description.ecad path for headless editorGen generation (default: embedded stock copy)")
	editorConfig := flags.String("editor-config", "", "stock Config dir for headless editorGen generation (default: derived/embedded)")
	editorLib := flags.String("editor-lib", "", "stock StreamingAssets webgl root for headless editorGen generation (default: derived)")
	diagnosticsMode := flags.String("diagnostics", "text", "diagnostics format: text (stock-shaped, default) or json (structured document on stdout, for editors)")
	indexPath := flags.String("index", "", "write the registry symbol index JSON to this path after a successful compile (for editors)")
	debugMode := flags.Bool("debug", false, "stock -d debug mode: keep StdLibrary log/assert calls instead of stripping them")
	cacheEnabled := flags.Bool("cache", true, "enable the L3 exact-bundle cache")
	cacheRoot := flags.String("cache-root", "", "cache root (default $CRAFTLAND_CACHE_DIR or <user cache>/craftland-toolchain/cache)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *assetsDir == "" || *outDir == "" {
		fmt.Fprintln(stderr, "fccompile: -i and -o are required")
		flags.Usage()
		return 2
	}
	// The binary's own directory is a release hint: a copy
	// installed into the Studio slot lives in the release dir
	// itself, at whatever install root the machine used.
	exeHint := ""
	if own, oerr := os.Executable(); oerr == nil {
		exeHint = filepath.Dir(own)
	}
	err := compileAll(*assetsDir, *outDir, *releaseDir, *editorDir, *mirrorSHA, *editorSHA, *cacheEnabled, *cacheRoot, *debugMode, *noGenerateEditor, *editorDesc, *editorConfig, *editorLib, *diagnosticsMode, *indexPath, testMode, exeHint, stdout, stderr)
	if err == nil {
		return 0
	}
	if !errors.Is(err, errCompileFailed) {
		// Stock-shaped load errors (InvalidSymbolFile,
		// SymbolIdentifierDuplicate) print bare, exactly
		// as stock prints them; everything else keeps
		// the fccompile: prefix.
		if strings.HasPrefix(err.Error(), "[Error_") {
			fmt.Fprintln(stderr, err)
		} else {
			fmt.Fprintln(stderr, "fccompile:", err)
		}
	}
	return 1
}

// devOnlyFlags are tokens only the dev CLI defines. Seeing
// any of them selects dev mode regardless of the binary name:
// Studio never sends them, so an operator can still drive an
// installed slot binary in dev mode. Note -i
// and -o are shared with the stock slot surface and are
// deliberately absent here.
var devOnlyFlags = map[string]bool{
	"-release": true, "--release": true,
	"-editor": true, "--editor": true,
	"-mirror-sha": true, "--mirror-sha": true,
	"-editor-sha": true, "--editor-sha": true,
	"-no-generate-editor": true, "--no-generate-editor": true,
	"-editor-desc": true, "--editor-desc": true,
	"-editor-config": true, "--editor-config": true,
	"-editor-lib": true, "--editor-lib": true,
	"-diagnostics": true, "--diagnostics": true,
	"-index": true, "--index": true,
	"-cache": true, "--cache": true,
	"-cache-root": true, "--cache-root": true,
	"-debug": true, "--debug": true,
}

// isSlotInvocation reports whether this invocation targets
// the Studio slot rather than the dev CLI: the binary carries
// a slot file name (fccompile_* — an installed slot binary
// must be indistinguishable from stock, including bare
// -ver/-h delegation), or argv carries stock slot flags
// (-e/-s/-bnd, separate or = form; the dev CLI uses -editor
// instead), or Studio set FCC_BUILD_KIND for the build. The
// bare fccompile.exe name does not select slot mode by
// itself: it is also the dev binary's installed name, so
// only slot argv/env select wrapper mode there. Dev-only
// flags override the name rule (checked first).
func isSlotInvocation(argv0 string, args []string) bool {
	// Stock dispatcher token `fc test ...` is a dev-CLI
	// surface (compile + fctest.exe), never the Studio slot.
	if len(args) > 0 && args[0] == "test" {
		return false
	}
	for _, a := range args {
		if a == "--" {
			break
		}
		key := a
		if eq := strings.IndexByte(a, '='); eq >= 0 {
			key = a[:eq]
		}
		if devOnlyFlags[key] {
			return false
		}
	}
	if strings.HasPrefix(filepath.Base(argv0), "fccompile_") {
		return true
	}
	if os.Getenv("FCC_BUILD_KIND") != "" {
		return true
	}
	for _, a := range args {
		switch a {
		case "-e", "-s", "-bnd":
			return true
		}
		if strings.HasPrefix(a, "-e=") || strings.HasPrefix(a, "-s=") || strings.HasPrefix(a, "-bnd=") {
			return true
		}
	}
	return false
}

// runWrap executes the Studio slot wrapper with this binary as
// ownExe (stock discovery looks beside it for the .real.exe
// backup first, then config/env/release paths).
func runWrap(args []string, stdout, stderr io.Writer) int {
	own, err := os.Executable()
	if err != nil {
		fmt.Fprintln(stderr, "fccompile:", err)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, "fccompile:", err)
		return 1
	}
	return studiowrap.Run(args, own, cwd, stdout, stderr, execStockRunner{})
}

// execStockRunner is the production studiowrap.StockRunner:
// process execution belongs to the binary layer (archguard
// core purity keeps os/exec out of internal packages).
type execStockRunner struct{}

func (execStockRunner) Run(exe string, args []string, dir string, stdout, stderr io.Writer) int {
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = os.Environ()
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(stderr, "fcwrap: stock run: %v\n", err)
		return 1
	}
	return 0
}

// compileAll loads inputs through backend, compiles, and
// publishes the verified bundle atomically. Diagnostics are
// printed to stderr; errCompileFailed distinguishes a rejected
// compile from I/O or wiring failures.
func compileAll(assetsDir, outDir, releaseFlag, editorFlag, mirrorSHA, editorSHA string, cacheEnabled bool, cacheRootFlag string, debugMode bool, noGenerateEditor bool, editorDesc, editorConfig, editorLib string, diagnosticsMode string, indexPath string, testMode bool, exeHint string, stdout, stderr io.Writer) error {
	jsonMode := diagnosticsMode == "json"
	if diagnosticsMode != "text" && !jsonMode {
		return fmt.Errorf("fccompile: -diagnostics must be text or json, got %q", diagnosticsMode)
	}
	wantIndex := indexPath != ""
	loadOpts := backend.LoadOptions{
		AssetsDir:       assetsDir,
		ReleaseDir:      releaseFlag,
		EditorDir:       editorFlag,
		MirrorSHA:       mirrorSHA,
		EditorSHA:       editorSHA,
		NoEditorGen:     noGenerateEditor,
		DescriptionECAD: editorDesc,
		StockConfigDir:  editorConfig,
		StockLibDir:     editorLib,
	}
	if exeHint != "" {
		loadOpts.ReleaseHints = []string{exeHint}
	}
	in, err := backend.LoadInputs(loadOpts)
	if err != nil {
		if jsonMode {
			fmt.Fprint(stdout, backend.RenderDiagnosticsErrorJSON(err.Error()))
		}
		return err
	}

	var cacheStore *blobstore.Store
	if cacheEnabled {
		if root, rerr := resolveCacheRoot(cacheRootFlag); rerr == nil {
			if st, oerr := blobstore.Open(blobstore.DefaultPolicy(root)); oerr == nil {
				cacheStore = st
			} else {
				fmt.Fprintf(stderr, "fccompile: cache disabled (%v)\n", oerr)
			}
		} else {
			fmt.Fprintf(stderr, "fccompile: cache disabled (%v)\n", rerr)
		}
	}

	vb, cerr := backend.New().Compile(in, backend.CompileOptions{
		Mode:      session.ModeFull,
		Manifest:  true,
		Cache:     cacheStore,
		Debug:     debugMode,
		WantIndex: wantIndex,
	})
	cwd, _ := os.Getwd()
	assetsAbs, _ := filepath.Abs(assetsDir)
	if cerr != nil {
		if errors.Is(cerr, backend.ErrCompileFailed) {
			if jsonMode {
				fmt.Fprint(stdout, backend.RenderDiagnosticsJSON(vb.Diagnostics, cwd, false))
			} else if rendered, ok := backend.RenderStockDiagnosticsForAssets(vb.Diagnostics, cwd, "", assetsAbs); ok {
				fmt.Fprint(stderr, rendered)
			} else {
				fmt.Fprint(stderr, backend.RenderDiagnosticRecords(vb.Diagnostics, cwd, "", 0))
			}
			return errCompileFailed
		}
		if jsonMode {
			fmt.Fprint(stdout, backend.RenderDiagnosticsErrorJSON(cerr.Error()))
		}
		return cerr
	}
	if !jsonMode {
		if rendered, ok := backend.RenderStockDiagnosticsForAssets(vb.Diagnostics, cwd, "", assetsAbs); ok {
			fmt.Fprint(stderr, rendered)
		}
	}

	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return err
	}
	if err := backend.Publish(absOut, vb); err != nil {
		if jsonMode {
			fmt.Fprint(stdout, backend.RenderDiagnosticsErrorJSON(err.Error()))
		}
		return err
	}
	if wantIndex {
		if len(vb.Index) == 0 {
			fmt.Fprintln(stderr, "fccompile: -index requested but no symbol index was produced (compile must reach the checker)")
		} else if werr := os.WriteFile(indexPath, []byte(backend.RenderSymbolIndexJSON(vb.Index, in.Root)), 0o644); werr != nil {
			return werr
		}
	}
	if jsonMode {
		fmt.Fprint(stdout, backend.RenderDiagnosticsJSON(vb.Diagnostics, cwd, true))
	}
	if cacheStore != nil {
		h, m, s := cacheStore.Counters()
		fmt.Fprintf(stderr, "fccompile: cache hits=%d misses=%d stores=%d\n", h, m, s)
	}
	if !jsonMode {
		fmt.Fprintf(stdout, "fccompile: wrote %d files to %s\n", len(vb.Files), outDir)
	}
	if testMode {
		runFctest(absOut, releaseFlag, stdout, stderr)
	}
	return nil
}

// runFctest executes the stock test runner over a freshly
// compiled bundle (stock `fc test` surface). The runner
// only initializes beside its own stock release files, so
// candidates are tried in order: beside this binary (the
// installed slot layout) then inside the release dir the
// user pointed at. The runner always exits 0 — pass/fail
// lives in its printed report — so its exit code is only
// surfaced when the process itself fails to run. A missing
// runner warns but never fails the (already successful)
// compile.
func runFctest(bundleDir, releaseDir string, stdout, stderr io.Writer) {
	var candidates []string
	// Release dir first: the runner only initializes beside
	// its stock release files; the beside-binary copy wins
	// only in the installed slot layout (same directory).
	if releaseDir != "" {
		candidates = append(candidates, filepath.Join(releaseDir, "fctest.exe"))
	}
	if own, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(own), "fctest.exe"))
	}
	runner := ""
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			runner = c
			break
		}
	}
	if runner == "" {
		fmt.Fprintln(stderr, "fccompile: test: stock test runner (fctest.exe) not found beside this binary or in the release dir; compile succeeded, tests not run")
		return
	}
	cmd := exec.Command(runner, "-i", bundleDir)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			fmt.Fprintln(stderr, "fccompile: test:", err)
		}
	}
}

// runCache is the cache administration CLI:
// `fccompile cache stats|purge [-root DIR] [-max-bytes N]
// [-max-age-days D]`. Stats is read-only apart from creating
// the root directories; purge runs Maintain (age expiry, then
// quota eviction oldest-first, locked entries skipped).
func runCache(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: fccompile cache stats|purge [-root DIR] [-max-bytes N] [-max-age-days D]")
		return 2
	}
	cmd := args[0]
	if cmd != "stats" && cmd != "purge" {
		fmt.Fprintf(stderr, "fccompile cache: unknown subcommand %q (want stats|purge)\n", cmd)
		return 2
	}
	flags := flag.NewFlagSet("fccompile cache "+cmd, flag.ContinueOnError)
	flags.SetOutput(stderr)
	rootFlag := flags.String("root", "", "cache root (default $CRAFTLAND_CACHE_DIR or <user cache>/craftland-toolchain/cache)")
	maxBytes := flags.Int64("max-bytes", 0, "total cache budget in bytes for purge (0 = default 1GiB)")
	maxAgeDays := flags.Int("max-age-days", 14, "expire entries older than this many days on purge (0 = no age expiry)")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	root, err := resolveCacheRoot(*rootFlag)
	if err != nil {
		fmt.Fprintln(stderr, "fccompile cache:", err)
		return 1
	}
	policy := blobstore.DefaultPolicy(root)
	if *maxBytes > 0 {
		policy.MaxBytes = *maxBytes
	}
	policy.MaxAge = time.Duration(*maxAgeDays) * 24 * time.Hour
	store, err := blobstore.Open(policy)
	if err != nil {
		fmt.Fprintln(stderr, "fccompile cache:", err)
		return 1
	}
	if cmd == "purge" {
		if err := store.Maintain(); err != nil {
			fmt.Fprintln(stderr, "fccompile cache:", err)
			return 1
		}
	}
	total, count, err := store.Stats()
	if err != nil {
		fmt.Fprintln(stderr, "fccompile cache:", err)
		return 1
	}
	fmt.Fprintf(stdout, "cache: %d entries, %d bytes at %s\n", count, total, root)
	return 0
}

// resolveCacheRoot picks the cache root: flag first, then
// $CRAFTLAND_CACHE_DIR, then the per-user cache dir's
// craftland-toolchain/cache (the cache.root reference token).
func resolveCacheRoot(flagVal string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	if env := os.Getenv("CRAFTLAND_CACHE_DIR"); env != "" {
		return env, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "craftland-toolchain", "cache"), nil
}
