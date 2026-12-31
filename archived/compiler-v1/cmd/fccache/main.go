// Command fccache inspects and maintains the machine-local L3 bundle cache.
// It intentionally has no compiler/wrapper dependencies beyond the public
// cache package so ops and crafttool can manage caches without loading the
// compiler engine.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"craftland/compiler/cache"
)

// version is stamped at build time by crafttool bundle
// (-ldflags -X main.version=...); source builds report "dev".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) > 0 && (args[0] == "-version" || args[0] == "--version" || args[0] == "version") {
		fmt.Fprintln(stdout, "fccache "+version)
		return 0
	}
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	command := args[0]
	fs := flag.NewFlagSet("fccache "+command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", defaultRoot(getenv), "cache root (default FC_CACHE_DIR or user cache)")
	var maxBytes int64
	var maxAge time.Duration
	policy := cache.DefaultPolicy()
	policy.RemoveLegacy = true
	policy.PruneAsync = false
	switch command {
	case "stats", "clean":
	case "prune":
		fs.Int64Var(&maxBytes, "max-bytes", -1, "maximum retained bytes")
	case "maintain":
		fs.Int64Var(&policy.MaxBytes, "max-bytes", policy.MaxBytes, "combined retained byte budget (0 = unbounded)")
		fs.DurationVar(&maxAge, "max-age", policy.MaxAge, "evict entries older than this duration")
		fs.Int64Var(&policy.LogMaxBytes, "log-max-bytes", policy.LogMaxBytes, "rotate active JSONL logs above this size")
		fs.IntVar(&policy.LogMaxFiles, "log-max-files", policy.LogMaxFiles, "maximum retained files per log")
		fs.BoolVar(&policy.RemoveLegacy, "remove-legacy", true, "delete pre-v2 l1/ and bundles/ layouts once v2 is active")
	default:
		fmt.Fprintf(stderr, "fccache: unknown command %q\n\n", command)
		printUsage(stderr)
		return 2
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "fccache: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	if command == "prune" && maxBytes < 0 {
		fmt.Fprintln(stderr, "fccache: prune requires -max-bytes")
		return 2
	}
	if command == "maintain" {
		if policy.MaxBytes < 0 || maxAge < 0 {
			fmt.Fprintln(stderr, "fccache: negative budget or age")
			return 2
		}
		policy.MaxAge = maxAge
	}
	store, err := cache.Open(*root)
	if err != nil {
		fmt.Fprintf(stderr, "fccache: %v\n", err)
		return 1
	}
	switch command {
	case "stats":
		stats, err := store.Stats()
		if err != nil {
			fmt.Fprintf(stderr, "fccache: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "root=%s\nl3_entries=%d\nl3_bytes=%d\n", store.Root(), stats.Entries, stats.Bytes)
		if !stats.Oldest.IsZero() {
			fmt.Fprintf(stdout, "l3_oldest=%s\nl3_newest=%s\n", stats.Oldest.UTC().Format("2006-01-02T15:04:05Z"), stats.Newest.UTC().Format("2006-01-02T15:04:05Z"))
		}
		for _, name := range []string{"v2/inc", "v2/l3"} {
			n, b := dirStats(filepath.Join(store.Root(), filepath.FromSlash(name)))
			if n > 0 || b > 0 {
				fmt.Fprintf(stdout, "dir.%s.files=%d\ndir.%s.bytes=%d\n", name, n, name, b)
			}
		}
	case "clean":
		removed, freed, err := store.Clean()
		if err != nil {
			fmt.Fprintf(stderr, "fccache: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "root=%s\nremoved=%d\nfreed=%d\n", store.Root(), removed, freed)
	case "prune":
		removed, freed, err := store.Prune(maxBytes)
		if err != nil {
			fmt.Fprintf(stderr, "fccache: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "root=%s\nremoved=%d\nfreed=%d\n", store.Root(), removed, freed)
	case "maintain":
		removed, freed, err := store.Maintain(policy)
		if err != nil {
			fmt.Fprintf(stderr, "fccache: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "root=%s\nremoved=%d\nfreed=%d\nmax_bytes=%d\n", store.Root(), removed, freed, policy.MaxBytes)
	}
	return 0
}

func defaultRoot(getenv func(string) string) string {
	if root := getenv("FC_CACHE_DIR"); root != "" {
		return root
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "craftland-toolchain", "cache")
	}
	return filepath.Join(".", ".fc-cache")
}

func dirStats(root string) (files int, bytes int64) {
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		files++
		bytes += info.Size()
		return nil
	})
	return files, bytes
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `fccache - inspect and maintain the L3 bundle cache

Usage:
  fccache stats [-root DIR]
  fccache clean [-root DIR]
  fccache prune -max-bytes N [-root DIR]
  fccache maintain [-root DIR] [-max-bytes N] [-max-age D] [-log-max-bytes N] [-log-max-files N] [-remove-legacy]

-root defaults to FC_CACHE_DIR or the per-user cache directory.
Stats reports L3 entries and, when present, on-disk sizes for v2/inc, l1 (legacy), bundles (legacy), and v2/l3.
Maintain enforces one combined budget over L1/L2/L3/logs and removes pre-v2 layouts.
`)
}
