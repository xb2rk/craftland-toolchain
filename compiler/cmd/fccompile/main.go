// Command fccompile is the compiler binary entry point.
//
// D0 wiring (Audit-1 A-ENTRY): builds the pinned Generation from
// the stock release and the project's editorGen snapshot, runs
// session.Compile over the Assets tree, and materializes the
// verified bundle under -o. This is the plain compile path; the
// Studio wrapper (project lock, serve/shadow modes) stays the
// deferred seam-studiowrap row in FEATURE-MATRIX.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/session"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

var errCompileFailed = errors.New("compile failed")

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "cache" {
		return runCache(args[1:], stdout, stderr)
	}
	flags := flag.NewFlagSet("fccompile", flag.ContinueOnError)
	flags.SetOutput(stderr)
	assetsDir := flags.String("i", "", "project Assets directory (required)")
	outDir := flags.String("o", "", "output directory for the compiled bundle (required)")
	releaseDir := flags.String("release", "", "stock release dir holding BuiltinSymbol.json and *.fcc libs (default $CRAFTLAND_STOCK_RELEASE or the standard Craftland Studio install)")
	editorDir := flags.String("editor", "", "editorGen dir (default <project>/Temp/UGCLanguage/editorGen when present)")
	mirrorSHA := flags.String("mirror-sha", "", "expected SHA-256 of BuiltinSymbol.json (optional pin)")
	editorSHA := flags.String("editor-sha", "", "expected SHA-256 of EditorGenSymbol.json (optional pin)")
	cacheEnabled := flags.Bool("cache", true, "enable the L3 exact-bundle cache (Phase 9.1b)")
	cacheRoot := flags.String("cache-root", "", "cache root (default $CRAFTLAND_CACHE_DIR or <user cache>/craftland-toolchain/cache)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *assetsDir == "" || *outDir == "" {
		fmt.Fprintln(stderr, "fccompile: -i and -o are required")
		flags.Usage()
		return 2
	}
	err := compileAll(*assetsDir, *outDir, *releaseDir, *editorDir, *mirrorSHA, *editorSHA, *cacheEnabled, *cacheRoot, stdout, stderr)
	if err == nil {
		return 0
	}
	if !errors.Is(err, errCompileFailed) {
		fmt.Fprintln(stderr, "fccompile:", err)
	}
	return 1
}

// compileAll builds the generation from disk, compiles the Assets
// tree, and writes the bundle. Diagnostics are printed to stderr;
// errCompileFailed distinguishes a rejected compile from I/O or
// wiring failures.
func compileAll(assetsDir, outDir, releaseFlag, editorFlag, mirrorSHA, editorSHA string, cacheEnabled bool, cacheRootFlag string, stdout, stderr io.Writer) error {
	absAssets, err := filepath.Abs(assetsDir)
	if err != nil {
		return err
	}
	projectRoot := filepath.Dir(absAssets)

	release, err := resolveRelease(releaseFlag)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(release, "BuiltinSymbol.json")); err != nil {
		return fmt.Errorf("stock release not found at %s (pass -release or set CRAFTLAND_STOCK_RELEASE): %w", release, err)
	}
	releaseFS := os.DirFS(release)
	mirror, _, err := toolchain.LoadMirror(releaseFS, "BuiltinSymbol.json", mirrorSHA)
	if err != nil {
		return err
	}
	libs, err := toolchain.LoadLibSources(releaseFS, ".", nil)
	if err != nil {
		return err
	}

	editorDir := editorFlag
	if editorDir == "" {
		editorDir = filepath.Join(projectRoot, "Temp", "UGCLanguage", "editorGen")
	}
	var ed *toolchain.EditorSnapshot
	var editorLibs []source.File
	stable := ""
	if _, err := os.Stat(filepath.Join(editorDir, "EditorGenSymbol.json")); err == nil {
		var loadErr error
		ed, stable, _, _, loadErr = toolchain.LoadEditorSnapshot(os.DirFS(editorDir), "EditorGenSymbol.json", editorSHA, toolchain.DefaultEditorContract())
		if loadErr != nil {
			return loadErr
		}
		editorLibs, err = toolchain.LoadEditorSources(os.DirFS(editorDir), ".", nil)
		if err != nil {
			return err
		}
	}

	gen := toolchain.NewGenerationFull(filepath.Base(projectRoot), mirror, libs, editorLibs, stable, ed)

	files, err := walkProject(absAssets, projectRoot)
	if err != nil {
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

	req := session.Request{Generation: gen, Files: files, Mode: session.ModeFull, Manifest: true, Cache: cacheStore}
	if ed != nil {
		req.Gate.Enforce = ed.Contract.EnforcePlatform
	}
	res := session.Compile(req)
	if res.Diags.HasErrors() {
		for _, d := range res.Diags.Items() {
			fmt.Fprintf(stderr, "%s: %s\n", d.Rule, d.Message)
		}
		return errCompileFailed
	}

	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return err
	}
	for name, data := range res.Bundle.Files {
		target := filepath.Join(absOut, filepath.FromSlash(name))
		if target != absOut && !strings.HasPrefix(target, absOut+string(filepath.Separator)) {
			return fmt.Errorf("bundle path %q escapes output dir", name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return err
		}
	}
	if cacheStore != nil {
		h, m, s := cacheStore.Counters()
		fmt.Fprintf(stderr, "fccompile: cache hits=%d misses=%d stores=%d\n", h, m, s)
	}
	fmt.Fprintf(stdout, "fccompile: wrote %d files to %s\n", len(res.Bundle.Files), outDir)
	return nil
}

// resolveRelease picks the stock release directory: flag first,
// then $CRAFTLAND_STOCK_RELEASE, then the standard per-user
// Craftland Studio install location (the same resolution the
// session real-project tests use).
func resolveRelease(flagVal string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	if env := os.Getenv("CRAFTLAND_STOCK_RELEASE"); env != "" {
		return env, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release"), nil
}

// walkProject reads every .fcg/.fcc under the Assets dir with
// paths relative to the project root, in sorted order — the same
// input shape the session harness builds.
func walkProject(assetsDir, root string) ([]source.File, error) {
	var files []source.File
	err := filepath.WalkDir(assetsDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".fcg" && ext != ".fcc" {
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
		files = append(files, source.File{Path: filepath.ToSlash(rel), Bytes: data})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// runCache is the cache administration CLI (Phase 9.1a):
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
