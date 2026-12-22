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
	switch command {
	case "stats", "clean":
	case "prune":
		fs.Int64Var(&maxBytes, "max-bytes", -1, "maximum retained bytes")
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
		fmt.Fprintf(stdout, "root=%s\nentries=%d\nbytes=%d\n", store.Root(), stats.Entries, stats.Bytes)
		if !stats.Oldest.IsZero() {
			fmt.Fprintf(stdout, "oldest=%s\nnewest=%s\n", stats.Oldest.UTC().Format("2006-01-02T15:04:05Z"), stats.Newest.UTC().Format("2006-01-02T15:04:05Z"))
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

func printUsage(w io.Writer) {
	fmt.Fprint(w, `fccache - inspect and maintain the L3 bundle cache

Usage:
  fccache stats [-root DIR]
  fccache clean [-root DIR]
  fccache prune -max-bytes N [-root DIR]

-root defaults to FC_CACHE_DIR or the per-user cache directory.
`)
}
