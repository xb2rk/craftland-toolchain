// Package crafttool implements the repo-local developer CLI.
//
// The package is stdlib-only. All commands operate on the repository root,
// discovered by walking up from the current working directory until go.work
// is found. Command behavior is exposed through Run so tests can drive it
// in-process without compiling a temporary binary.
package crafttool

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const versionLine = "crafttool dev"

// Run executes a crafttool subcommand and returns a process exit code.
//
// Exit codes:
//
//	0 - success
//	1 - verification or environment failure
//	2 - usage error (unknown command or flag)
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}

	root, err := findRoot(".")
	if err != nil {
		fmt.Fprintf(stderr, "crafttool: %v\n", err)
		return 1
	}

	switch args[0] {
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	case "version":
		return cmdVersion(root, stdout)
	case "doctor":
		return cmdDoctor(root, stdout, stderr)
	case "bootstrap":
		return cmdBootstrap(root, stdout, stderr)
	case "verify":
		return cmdVerify(root, args[1:], stdout, stderr)
	case "bench":
		return cmdBench(root, args[1:], stdout, stderr)
	case "parity":
		return cmdParity(root, args[1:], stdout, stderr)
	case "cache":
		return cmdCache(root, args[1:], stdout, stderr)
	case "bundle":
		return cmdBundle(root, args[1:], stdout, stderr)
	case "install":
		return cmdInstall(root, args[1:], stdout, stderr)
	case "uninstall":
		return cmdUninstall(root, args[1:], stdout, stderr)
	case "patchmods":
		return cmdPatchmods(root, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "crafttool: unknown command %q\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `crafttool - repo-local entrypoint for craftland-toolchain

Usage:
  crafttool <command> [flags]

Commands:
  bootstrap          Check required tools and install npm dependencies (npm ci)
  doctor             Print toolchain versions and required files
  bench              Run compiler benchmarks (default hermetic mini)
  cache stats|clean|prune
                     Inspect or maintain the L3 bundle cache
  parity             Run corpus/project parity tests against stock
  help               Show this help
  verify [--skip-format]
                     Run gofmt, go vet, go test and prettier check
  bundle [--out dist] [--os windows] [--arch amd64]
                     Build fcwrap (slot) + fccompile, stamp version, zip bundle with checksums
  install --from <zip|dir|binary> [--slot dir]
                     Install the wrapper (fcwrap) into the Studio compiler slot (stock backed up once)
  install --build [--slot dir]
                     One-command install from this checkout: build fccompile, then install into the slot
  uninstall [--slot dir]
                     Restore the backed-up stock compiler
  patchmods sync --source <runtime-dir> --dest <dir> [--apply] [--allow-live]
                     Sync the _patchmods runtime layout into a Studio install (dry-run default)
  version            Print the repository version from VERSION

The CLI only orchestrates units. Domain logic belongs in compiler/,
asar/ or their own modules, never in crafttool.
`)
}

// findRoot walks up from start looking for go.work, the workspace marker.
func findRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.work not found; run crafttool from inside the repository")
		}
		dir = parent
	}
}

func readVersion(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(b))
	if v == "" {
		return "", errors.New("VERSION is empty")
	}
	return v, nil
}

func cmdVersion(root string, stdout io.Writer) int {
	v, err := readVersion(root)
	if err != nil {
		fmt.Fprintf(stdout, "%s (VERSION unavailable: %v)\n", versionLine, err)
		return 1
	}
	fmt.Fprintf(stdout, "%s (repo %s)\n", versionLine, v)
	return 0
}

func cmdDoctor(root string, stdout, stderr io.Writer) int {
	fmt.Fprintf(stdout, "repo root: %s\n", root)

	requiredTools := []struct {
		name string
		args []string
	}{
		{"go", []string{"version"}},
		{"node", []string{"--version"}},
		{"npm", []string{"--version"}},
		{"git", []string{"--version"}},
	}

	failed := false
	for _, tool := range requiredTools {
		out, err := capture("", tool.name, tool.args...)
		if err != nil {
			fmt.Fprintf(stdout, "[missing] %-4s (%v)\n", tool.name, err)
			failed = true
			continue
		}
		fmt.Fprintf(stdout, "[ok]      %-4s %s\n", tool.name, out)
	}

	requiredFiles := []string{
		"go.work",
		"AGENTS.md",
		"package.json",
		"package-lock.json",
		"VERSION",
		filepath.Join("docs", "REFERENCE-INDEX.json"),
		filepath.Join(".agents", "REFERENCES.md"),
	}
	for _, rel := range requiredFiles {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			fmt.Fprintf(stdout, "[missing] %s\n", rel)
			failed = true
		} else {
			fmt.Fprintf(stdout, "[ok]      %s\n", rel)
		}
	}

	if err := checkReferences(root, stdout, stderr); err != nil {
		fmt.Fprintf(stdout, "[drift]   %v\n", err)
		failed = true
	}

	if checkMachineState(root, stdout, stderr) {
		failed = true
	}

	if !prettierInstalled(root) {
		fmt.Fprintln(stdout, "[warn]    node_modules/prettier missing; run `crafttool bootstrap`")
	}
	if _, err := os.Stat(filepath.Join(root, "node_modules")); err != nil {
		fmt.Fprintln(stdout, "[warn]    node_modules missing; run `crafttool bootstrap`")
	}

	if failed {
		fmt.Fprintln(stderr, "doctor: required toolchain or files missing")
		return 1
	}
	fmt.Fprintln(stdout, "doctor: OK")
	return 0
}

func cmdBootstrap(root string, stdout, stderr io.Writer) int {
	// Tool checks are required before touching npm.
	for _, tool := range []string{"go", "node", "npm"} {
		if !toolAvailable(tool) {
			fmt.Fprintf(stderr, "bootstrap: required tool %q not found\n", tool)
			return 1
		}
	}

	lock := filepath.Join(root, "package-lock.json")
	if _, err := os.Stat(lock); err != nil {
		fmt.Fprintf(stderr, "bootstrap: %s missing; run `npm install` once and commit the lockfile\n", lock)
		return 1
	}

	if prettierInstalled(root) {
		fmt.Fprintln(stdout, "[bootstrap] npm dependencies already installed; skipping npm ci")
	} else {
		fmt.Fprintln(stdout, "[bootstrap] installing npm dependencies (npm ci)...")
		if err := runNPM(root, stdout, stderr, "ci"); err != nil {
			fmt.Fprintf(stderr, "bootstrap: npm ci failed: %v\n", err)
			return 1
		}
	}

	modules, err := workspaceModules(root)
	if err != nil {
		fmt.Fprintf(stderr, "bootstrap: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "[bootstrap] Go workspace modules: %s\n", strings.Join(modules, ", "))
	fmt.Fprintln(stdout, "[bootstrap] OK; next: go run ./tools/cmd/crafttool verify")
	return 0
}

func cmdVerify(root string, args []string, stdout, stderr io.Writer) int {
	skipFormat := false
	for _, arg := range args {
		switch arg {
		case "--skip-format":
			skipFormat = true
		case "-h", "--help":
			fmt.Fprintln(stdout, "usage: crafttool verify [--skip-format]")
			return 0
		default:
			fmt.Fprintf(stderr, "verify: unknown flag %q\n", arg)
			return 2
		}
	}

	modules, err := workspaceModules(root)
	if err != nil {
		fmt.Fprintf(stderr, "verify: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout, "[verify] publish label selection")
	if err := checkPublishLabelSelection(root); err != nil {
		fmt.Fprintf(stderr, "verify: %v\n", err)
		return 1
	}

	if err := checkAsarGates(root, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "verify: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout, "[verify] gofmt")
	if err := checkGofmt(root, modules, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "verify: gofmt warning: %v\n", err)
	}

	for _, mod := range modules {
		dir := filepath.Join(root, mod)

		fmt.Fprintf(stdout, "[verify] go vet ./... (%s)\n", mod)
		if err := run("go", dir, stdout, stderr, "vet", "./..."); err != nil {
			fmt.Fprintf(stderr, "verify: go vet failed in %s: %v\n", mod, err)
			return 1
		}

		fmt.Fprintf(stdout, "[verify] go test ./... (%s)\n", mod)
		if err := run("go", dir, stdout, stderr, "test", "./..."); err != nil {
			fmt.Fprintf(stderr, "verify: go test failed in %s: %v\n", mod, err)
			return 1
		}
	}

	if skipFormat {
		fmt.Fprintln(stdout, "[verify] prettier check skipped (--skip-format)")
	} else {
		if !prettierInstalled(root) {
			fmt.Fprintln(stderr, "verify: prettier not installed; run `crafttool bootstrap` first")
			return 1
		}
		fmt.Fprintln(stdout, "[verify] prettier check")
		if err := runNPM(root, stdout, stderr, "run", "format:check"); err != nil {
			fmt.Fprintf(stderr, "verify: prettier check warning: %v\n", err)
		}
	}

	fmt.Fprintln(stdout, "[verify] OK")
	return 0
}

// normalizeInventory collapses table padding and blank lines so the
// committed (prettier-formatted) spec inventory can be compared with
// raw generator output.
func normalizeInventory(text string) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		// Skip markdown table separator rows (|---|---|), whose padding
		// differs structurally between raw and prettier-formatted output.
		if strings.Trim(line, "-| :") == "" {
			continue
		}
		out = append(out, strings.Join(fields, " "))
	}
	return strings.Join(out, "\n")
}

// checkAsarGates runs the asar-v2 catalog gate that Go cannot see:
// Zod schema validation of the unified catalog (including selection
// closure and the mandatory publish-route label). Requires a built
// asar/v2 dist; fails closed with a hint.
func checkAsarGates(root string, stdout, stderr io.Writer) error {
	asarDir := filepath.Join(root, "asar", "v2")
	cliJS := filepath.Join(asarDir, "dist", "src", "cli.js")
	if _, err := os.Stat(cliJS); err != nil {
		return fmt.Errorf("asar-v2 dist not built (%s); run `npm --prefix asar/v2 run build` first", cliJS)
	}
	fmt.Fprintln(stdout, "[verify] asar-v2 catalog validate")
	if err := run("node", asarDir, stdout, stderr, "dist/src/cli.js", "catalog", "validate", "catalog"); err != nil {
		return fmt.Errorf("asar-v2 catalog validate failed: %w", err)
	}
	// Stock gate: when a frozen/live stock is discoverable, the whole
	// catalog must apply cleanly under --strict. Without any stock (CI),
	// this degrades to a loud skip rather than a silent pass.
	stock := findAsarStock(root)
	if stock == "" {
		fmt.Fprintln(stdout, "[verify] asar-v2 stock gate skipped: no stock found (set CRAFTLAND_STOCK_ASAR or restore evidence/v2/stock/app-32d0f0d4.asar)")
		return nil
	}
	fmt.Fprintln(stdout, "[verify] asar-v2 stock strict verify")
	if err := run("node", asarDir, stdout, stderr, "dist/src/cli.js", "verify", "--stock", stock, "--catalog", "catalog", "--strict"); err != nil {
		return fmt.Errorf("asar-v2 stock strict verify failed (%s): %w", stock, err)
	}
	return nil
}

func findAsarStock(root string) string {
	candidates := []string{}
	if env := os.Getenv("CRAFTLAND_STOCK_ASAR"); env != "" {
		candidates = append(candidates, env)
	}
	candidates = append(candidates, filepath.Join(root, "evidence", "v2", "stock", "app-32d0f0d4.asar"))
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidates = append(candidates, filepath.Join(local, "Programs", "Craftland Studio", "resources", "app.real.asar"))
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if root := os.Getenv(env); root != "" {
			candidates = append(candidates, filepath.Join(root, "Craftland Studio", "resources", "app.real.asar"))
		}
	}
	if studio := os.Getenv("CRAFTLAND_STUDIO_DIR"); studio != "" {
		candidates = append(candidates, filepath.Join(studio, "resources", "app.real.asar"))
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func cmdBench(root string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	fs.SetOutput(stderr)
	bench := fs.String("bench", "BenchmarkCompileHermeticMini", "benchmark regexp")
	benchtime := fs.String("benchtime", "1x", "go test -benchtime value")
	module := fs.String("module", "compiler", "workspace module containing the benchmark")
	pkg := fs.String("package", "./internal/compiler", "package inside the module")
	project := fs.String("project", "", "project directory exported as FC_TEST_PROJECT")
	compilerPath := fs.String("compiler", "", "stock compiler exported as FC_TEST_COMPILER")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "bench: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	if !filepath.IsLocal(*module) || !filepath.IsLocal(*pkg) {
		fmt.Fprintln(stderr, "bench: -module and -package must stay inside the repository")
		return 2
	}
	dir := filepath.Join(root, filepath.FromSlash(*module))
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		fmt.Fprintf(stderr, "bench: %s is not a Go module: %v\n", dir, err)
		return 1
	}
	extra := []string{}
	if *project != "" {
		extra = append(extra, "FC_TEST_PROJECT="+absFrom(root, *project))
	}
	if *compilerPath != "" {
		extra = append(extra, "FC_TEST_COMPILER="+absFrom(root, *compilerPath))
	}
	fmt.Fprintf(stdout, "[bench] module=%s package=%s bench=%s benchtime=%s\n", *module, *pkg, *bench, *benchtime)
	if err := runWithEnv("go", dir, stdout, stderr, extra,
		"test", *pkg, "-run", "^$", "-bench", *bench, "-benchtime", *benchtime, "-count=1"); err != nil {
		fmt.Fprintf(stderr, "bench: %v\n", err)
		return 1
	}
	return 0
}

func cmdParity(root string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("parity", flag.ContinueOnError)
	fs.SetOutput(stderr)
	project := fs.String("project", "", "Studio project directory exported as FC_TEST_PROJECT")
	editorGen := fs.String("editorgen", "", "EditorGen directory exported as FC_TEST_EDITORGEN")
	compilerPath := fs.String("compiler", "", "stock compiler exported as FC_TEST_COMPILER")
	testPattern := fs.String("test", "^(TestParityCorpusWithStock|TestParityProjectWithStock|TestParityCarrierMetadataWithStock|TestCarrierIdentityWithStock)$", "go test -run pattern")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "parity: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	extra := []string{"FC_REQUIRE_STOCK_PARITY=1"}
	if *project != "" {
		extra = append(extra, "FC_TEST_PROJECT="+absFrom(root, *project))
	}
	if *editorGen != "" {
		extra = append(extra, "FC_TEST_EDITORGEN="+absFrom(root, *editorGen))
	}
	if *compilerPath != "" {
		extra = append(extra, "FC_TEST_COMPILER="+absFrom(root, *compilerPath))
	}
	fmt.Fprintf(stdout, "[parity] pattern=%s\n", *testPattern)
	if err := runWithEnv("go", root, stdout, stderr, extra,
		"test", "./compiler/internal/compiler", "-run", *testPattern, "-count=1", "-v"); err != nil {
		fmt.Fprintf(stderr, "parity: %v\n", err)
		return 1
	}
	return 0
}

func cmdCache(root string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdout, `usage: crafttool cache <stats|clean|prune|maintain> [--root DIR] [--max-bytes N]

The command delegates to fccompile cache so cache layout and safety
checks stay in the compiler cache package. clean/prune/maintain all map
to purge (the log-rotation flags have no fccompile-cache equivalent and
are rejected when set explicitly).
`)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	command := args[0]
	switch command {
	case "stats", "clean", "prune", "maintain":
	default:
		fmt.Fprintf(stderr, "cache: unknown command %q\n", command)
		return 2
	}
	fs := flag.NewFlagSet("cache "+command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	cacheRoot := fs.String("root", "", "cache root (default $CRAFTLAND_CACHE_DIR or user cache)")
	maxBytes := fs.Int64("max-bytes", -1, "maximum retained bytes (prune)")
	maxAge := fs.Duration("max-age", 14*24*time.Hour, "evict entries older than this duration (maintain)")
	logMaxBytes := fs.Int64("log-max-bytes", 8<<20, "rotate active JSONL logs above this size (maintain)")
	logMaxFiles := fs.Int("log-max-files", 3, "maximum retained files per log (maintain)")
	removeLegacy := fs.Bool("remove-legacy", true, "delete pre-v2 l1/ and bundles/ layouts (maintain)")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "cache: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	if command == "prune" && *maxBytes < 0 {
		fmt.Fprintln(stderr, "cache: prune requires --max-bytes")
		return 2
	}
	// Log-rotation flags belonged to the never-landed fccache
	// binary; reject them loudly instead of silently ignoring.
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	for _, name := range []string{"log-max-bytes", "log-max-files", "remove-legacy"} {
		if set[name] {
			fmt.Fprintf(stderr, "cache: --%s is unsupported by the fccompile cache delegation\n", name)
			return 2
		}
	}
	_ = logMaxBytes
	_ = logMaxFiles
	_ = removeLegacy
	sub := "purge"
	if command == "stats" {
		sub = "stats"
	}
	cacheArgs := []string{"run", "./compiler/cmd/fccompile", "cache", sub}
	if *cacheRoot != "" {
		cacheArgs = append(cacheArgs, "-root", *cacheRoot)
	}
	if command != "stats" {
		budget := *maxBytes
		if budget < 0 {
			budget = 1 << 30
		}
		days := int((*maxAge).Round(24*time.Hour) / (24 * time.Hour))
		cacheArgs = append(cacheArgs,
			"-max-bytes", fmt.Sprintf("%d", budget),
			"-max-age-days", fmt.Sprintf("%d", days),
		)
	}
	if err := run("go", root, stdout, stderr, cacheArgs...); err != nil {
		fmt.Fprintf(stderr, "cache: %v\n", err)
		return 1
	}
	return 0
}

func absFrom(root, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(root, filepath.FromSlash(p))
}

func checkGofmt(root string, modules []string, stdout, stderr io.Writer) error {
	if len(modules) == 0 {
		return errors.New("no Go modules found in go.work")
	}
	args := append([]string{"-l"}, modules...)
	cmd := exec.Command("gofmt", args...)
	cmd.Dir = root
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		fmt.Fprint(stderr, errOut.String())
		return err
	}
	unformatted := strings.TrimSpace(out.String())
	if unformatted != "" {
		fmt.Fprintf(stdout, "gofmt would change:\n%s\n", unformatted)
		return errors.New("unformatted Go files; run `gofmt -w` on the paths above")
	}
	return nil
}

// workspaceModules parses go.work and returns module directories (as written,
// with "./" removed and forward slashes normalized for display/tests).
func workspaceModules(root string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(root, "go.work"))
	if err != nil {
		return nil, err
	}
	return parseGoWork(string(b))
}

func parseGoWork(content string) ([]string, error) {
	var modules []string
	sc := bufio.NewScanner(strings.NewReader(content))
	inBlock := false
	for sc.Scan() {
		line := sc.Text()
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch {
		case inBlock:
			if line == ")" {
				inBlock = false
				continue
			}
			modules = append(modules, cleanModulePath(line))
		case line == "use (":
			inBlock = true
		case strings.HasPrefix(line, "use ("):
			rest := strings.TrimSpace(strings.TrimPrefix(line, "use ("))
			if rest != "" && rest != ")" {
				modules = append(modules, cleanModulePath(strings.TrimSuffix(rest, ")")))
			}
			if !strings.HasSuffix(rest, ")") {
				inBlock = true
			}
		case strings.HasPrefix(line, "use "):
			modules = append(modules, cleanModulePath(strings.TrimSpace(strings.TrimPrefix(line, "use "))))
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(modules) == 0 {
		return nil, errors.New("go.work has no use directives")
	}
	return modules, nil
}

func cleanModulePath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.Trim(p, `"`)
	p = strings.TrimPrefix(p, "./")
	return filepath.ToSlash(p)
}

func capture(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// toolAvailable reports whether a required CLI tool can print its version.
// go uses a subcommand ("go version") while node/npm/git use "--version".
func toolAvailable(name string) bool {
	args := []string{"--version"}
	if name == "go" {
		args = []string{"version"}
	}
	_, err := capture("", name, args...)
	return err == nil
}

func run(name, dir string, stdout, stderr io.Writer, args ...string) error {
	return runWithEnv(name, dir, stdout, stderr, nil, args...)
}

func runWithEnv(name, dir string, stdout, stderr io.Writer, extraEnv []string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = mergeEnv(os.Environ(), extraEnv)
	return cmd.Run()
}

// mergeEnv appends extra KEY=VALUE pairs, replacing existing keys so an
// explicit CLI value always wins over the caller's environment.
func mergeEnv(base, extra []string) []string {
	if len(extra) == 0 {
		return append([]string(nil), base...)
	}
	replaced := map[string]bool{}
	for _, item := range extra {
		if i := strings.IndexByte(item, '='); i > 0 {
			replaced[strings.ToUpper(item[:i])] = true
		}
	}
	out := make([]string, 0, len(base)+len(extra))
	for _, item := range base {
		i := strings.IndexByte(item, '=')
		if i > 0 && replaced[strings.ToUpper(item[:i])] {
			continue
		}
		out = append(out, item)
	}
	return append(out, extra...)
}

func prettierInstalled(root string) bool {
	names := []string{"prettier"}
	if runtime.GOOS == "windows" {
		names = []string{"prettier.cmd", "prettier"}
	}
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(root, "node_modules", ".bin", name)); err == nil {
			return true
		}
	}
	return false
}

// runNPM invokes npm. On Windows npm is a .cmd shim, so route through cmd.exe
// to avoid CreateProcess failing on a script file.
func runNPM(dir string, stdout, stderr io.Writer, args ...string) error {
	if runtime.GOOS == "windows" {
		cmdArgs := append([]string{"/d", "/c", "npm"}, args...)
		return run("cmd.exe", dir, stdout, stderr, cmdArgs...)
	}
	return run("npm", dir, stdout, stderr, args...)
}
