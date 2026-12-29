// Command fccompile is the compiler binary entry point.
//
// Phase 9.4 wiring: a thin flag shell over internal/backend —
// LoadInputs builds the pinned generation + project snapshot,
// Backend.Compile produces the verified bundle, and Publish
// writes it atomically under -o. All compile-path glue lives in
// backend now; this file keeps only flags, the cache-store open
// for the compile path, and the cache admin subcommand. The
// Studio wrapper (project lock, serve/shadow modes) stays the
// deferred seam-studiowrap row in FEATURE-MATRIX.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/session"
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

// compileAll loads inputs through backend, compiles, and
// publishes the verified bundle atomically. Diagnostics are
// printed to stderr; errCompileFailed distinguishes a rejected
// compile from I/O or wiring failures.
func compileAll(assetsDir, outDir, releaseFlag, editorFlag, mirrorSHA, editorSHA string, cacheEnabled bool, cacheRootFlag string, stdout, stderr io.Writer) error {
	in, err := backend.LoadInputs(backend.LoadOptions{
		AssetsDir:  assetsDir,
		ReleaseDir: releaseFlag,
		EditorDir:  editorFlag,
		MirrorSHA:  mirrorSHA,
		EditorSHA:  editorSHA,
	})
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

	vb, cerr := backend.New().Compile(in, backend.CompileOptions{
		Mode:     session.ModeFull,
		Manifest: true,
		Cache:    cacheStore,
	})
	if cerr != nil {
		if errors.Is(cerr, backend.ErrCompileFailed) {
			for _, d := range vb.Diagnostics {
				fmt.Fprintf(stderr, "%s: %s\n", d.Rule, d.Message)
			}
			return errCompileFailed
		}
		return cerr
	}

	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return err
	}
	if err := backend.Publish(absOut, vb); err != nil {
		return err
	}
	if cacheStore != nil {
		h, m, s := cacheStore.Counters()
		fmt.Fprintf(stderr, "fccompile: cache hits=%d misses=%d stores=%d\n", h, m, s)
	}
	fmt.Fprintf(stdout, "fccompile: wrote %d files to %s\n", len(vb.Files), outDir)
	return nil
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
