package studiowrap

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/backend"
	"craftland/compiler/contract"
	"craftland/compiler/internal/parallel"
)

// Version is the fccompiler binary version, stamped at build time by
// crafttool bundle (-ldflags -X .../internal/studiowrap.Version=...);
// source builds report "dev".
var Version = "dev"

// RunDev is the direct dev-mode entry point (the former fcbackend
// CLI): load inputs, compile, validate, write the output tree plus a
// proof JSON report. Flags take precedence over FC_BACKEND_*
// environment variables, which take precedence over defaults.
func RunDev(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	for _, a := range args {
		if a == "-version" || a == "--version" || a == "-ver" {
			fmt.Fprintln(stdout, "fccompiler "+Version)
			return 0
		}
	}
	cfg, err := parseDevConfig(args, getenv, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "fccompiler: %v\n", err)
		return 2
	}
	if cfg.kind == contract.InvocationPublish {
		fmt.Fprintln(stderr, "fccompiler: warning: kind=publish on the dev path still emits with the toolchain backend (kind only enters bundle identity); for stock-direct publish use the Studio slot wrapper")
	}
	session, err := backend.LoadSession(context.Background(), backend.LoadOptions{
		ProjectID:           filepath.Base(cfg.root),
		Kind:                cfg.kind,
		Root:                cfg.root,
		AssetsDir:           cfg.assets,
		EditorGenDir:        cfg.editorGen,
		CompilerPath:        cfg.compilerPath,
		ToolchainDir:        cfg.toolchain,
		Debug:               cfg.debug,
		Optimize:            cfg.optimize,
		DialectID:           cfg.dialect,
		DialectProfilesPath: cfg.profiles,
		CacheDir:            cfg.cache,
	})
	if err != nil {
		fmt.Fprintf(stderr, "fccompiler: %v\n", err)
		return 1
	}
	bundle, err := session.Compile(context.Background(), contract.CompileOptions{
		Workers:  cfg.workers,
		CacheDir: cfg.cache,
	})
	if err != nil {
		report, _ := json.MarshalIndent(struct {
			Error       string                    `json:"error"`
			Diagnostics []contract.Diagnostic     `json:"diagnostics,omitempty"`
			Validation  contract.ValidationResult `json:"validation"`
		}{err.Error(), bundle.Diagnostics, bundle.Validation}, "", "  ")
		fmt.Fprintln(stderr, string(report))
		return 1
	}
	if err := os.MkdirAll(cfg.out, 0o755); err != nil {
		fmt.Fprintf(stderr, "fccompiler: %v\n", err)
		return 1
	}
	names := make([]string, 0, len(bundle.Files))
	for name := range bundle.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(cfg.out, name), bundle.Files[name], 0o644); err != nil {
			fmt.Fprintf(stderr, "fccompiler: %v\n", err)
			return 1
		}
	}
	report, err := json.MarshalIndent(struct {
		Identity contract.BundleIdentity `json:"identity"`
		Proof    contract.Proof          `json:"proof"`
		Files    int                     `json:"files"`
	}{bundle.Identity, bundle.Proof, len(bundle.Files)}, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "fccompiler: %v\n", err)
		return 1
	}
	if cfg.proof != "" {
		if err := os.WriteFile(cfg.proof, append(report, '\n'), 0o644); err != nil {
			fmt.Fprintf(stderr, "fccompiler: %v\n", err)
			return 1
		}
	}
	fmt.Fprintln(stdout, string(report))
	return 0
}

type devConfig struct {
	root, assets, editorGen, compilerPath, toolchain, out string
	cache, proof, profiles, dialect                       string
	workers                                               int
	debug, optimize                                       bool
	kind                                                  contract.InvocationKind
}

func parseDevConfig(args []string, getenv func(string) string, stderr io.Writer) (devConfig, error) {
	var (
		root, assets, editorGen, compilerPath, toolchain, out string
		cache, parseCache, proof, profiles, dialect           string
		workers                                               int
		debug, optimize                                       bool
		kind                                                  string
	)
	fs := flag.NewFlagSet("fccompiler", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&root, "root", "", "project root (defaults to parent of -assets)")
	fs.StringVar(&assets, "assets", "", "Assets source directory (default <root>/Assets)")
	fs.StringVar(&editorGen, "editorGen", "", "EditorGen snapshot directory")
	fs.StringVar(&compilerPath, "compiler", "", "pinned stock compiler executable used only for toolchain identity/libraries")
	fs.StringVar(&toolchain, "toolchain", "", "toolchain library directory (default directory of -compiler)")
	fs.StringVar(&out, "out", "", "output directory for emitted files")
	fs.IntVar(&workers, "workers", 0, "maximum source/lowering workers (default min(NumCPU,4))")
	fs.BoolVar(&debug, "debug", false, "emit debug graphs")
	fs.BoolVar(&optimize, "optimize", false, "set the optimize identity bit (OB56 emission is unchanged)")
	fs.StringVar(&cache, "cache", "", "optional L1/L2 cache directory")
	fs.StringVar(&parseCache, "parseCache", "", "deprecated alias for -cache")
	fs.StringVar(&proof, "proof", "", "optional path to write the proof JSON")
	fs.StringVar(&kind, "kind", "", "invocation kind: preview or publish (default preview)")
	fs.StringVar(&profiles, "profiles", "", "optional alternate reviewed dialect profiles JSON")
	fs.StringVar(&dialect, "dialect", "", "optional dialect ID to pin")
	if err := fs.Parse(args); err != nil {
		return devConfig{}, err
	}
	if fs.NArg() != 0 {
		return devConfig{}, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	resolveString := func(name, envName, value string) string {
		if set[name] {
			return value
		}
		if env := strings.TrimSpace(getenv(envName)); env != "" {
			return env
		}
		return value
	}
	resolveBool := func(name, envName string, value bool) bool {
		if set[name] {
			return value
		}
		switch strings.ToLower(strings.TrimSpace(getenv(envName))) {
		case "1", "true", "yes", "on":
			return true
		}
		return value
	}
	cfg := devConfig{
		root:         resolveString("root", "FC_BACKEND_ROOT", root),
		assets:       resolveString("assets", "FC_BACKEND_ASSETS", assets),
		editorGen:    resolveString("editorGen", "FC_BACKEND_EDITORGEN", editorGen),
		compilerPath: resolveString("compiler", "FC_BACKEND_COMPILER", compilerPath),
		toolchain:    resolveString("toolchain", "FC_BACKEND_TOOLCHAIN", toolchain),
		out:          resolveString("out", "FC_BACKEND_OUT", out),
		cache:        resolveString("cache", "FC_BACKEND_CACHE", cache),
		proof:        resolveString("proof", "FC_BACKEND_PROOF", proof),
		profiles:     resolveString("profiles", "FC_BACKEND_PROFILES", profiles),
		dialect:      resolveString("dialect", "FC_BACKEND_DIALECT", dialect),
		workers:      workers,
		debug:        resolveBool("debug", "FC_BACKEND_DEBUG", debug),
		optimize:     resolveBool("optimize", "FC_BACKEND_OPTIMIZE", optimize),
	}
	if !set["cache"] && cfg.cache == "" {
		cfg.cache = resolveString("parseCache", "FC_BACKEND_PARSE_CACHE", parseCache)
	}
	if set["workers"] {
		if workers <= 0 {
			return devConfig{}, fmt.Errorf("workers must be a positive integer")
		}
		cfg.workers = workers
	} else if raw := strings.TrimSpace(getenv("FC_BACKEND_WORKERS")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return devConfig{}, fmt.Errorf("workers must be a positive integer")
		}
		cfg.workers = n
	} else {
		cfg.workers = parallel.DefaultWorkers()
	}
	if cfg.assets == "" || cfg.editorGen == "" || cfg.compilerPath == "" || cfg.out == "" {
		return devConfig{}, fmt.Errorf("-assets, -editorGen, -compiler and -out are required (or set FC_BACKEND_ASSETS/EDITORGEN/COMPILER/OUT)")
	}
	if cfg.root == "" {
		cfg.root = filepath.Dir(filepath.Clean(cfg.assets))
	}
	if cfg.toolchain == "" {
		cfg.toolchain = filepath.Dir(cfg.compilerPath)
	}
	if kind == "" {
		kind = strings.TrimSpace(getenv("FC_BACKEND_KIND"))
	}
	if kind == "" {
		kind = string(contract.InvocationPreview)
	}
	cfg.kind = contract.InvocationKind(kind)
	if cfg.kind != contract.InvocationPreview && cfg.kind != contract.InvocationPublish {
		return devConfig{}, fmt.Errorf("invalid -kind %q (want preview or publish)", kind)
	}
	return cfg, nil
}
