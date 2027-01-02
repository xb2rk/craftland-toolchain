package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"craftland/compiler/internal/blobstore"
)

// TestStripTestArg pins the stock `fc test` surface: a
// leading "test" token is consumed by the dev CLI (compile
// then run fctest.exe); anything else passes through.
func TestStripTestArg(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want []string
	}{
		{"test with flags", []string{"test", "-i", "Assets", "-o", "out"}, []string{"-i", "Assets", "-o", "out"}},
		{"test alone", []string{"test"}, []string{}},
		{"no test", []string{"-i", "Assets"}, []string{"-i", "Assets"}},
		{"empty", nil, nil},
		{"test later is not a subcommand", []string{"-i", "test"}, []string{"-i", "test"}},
	}
	for _, tc := range cases {
		got, isTest := stripTestArg(tc.args)
		if isTest != (len(tc.args) > 0 && tc.args[0] == "test") {
			t.Errorf("%s: isTest = %v", tc.name, isTest)
		}
		if len(got) != len(tc.want) {
			t.Errorf("%s: rest = %v, want %v", tc.name, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s: rest[%d] = %q, want %q", tc.name, i, got[i], tc.want[i])
			}
		}
	}
}

// TestIsSlotInvocation pins the unified-binary dispatch: stock
// slot argv (-e/-s/-bnd, separate or = form), FCC_BUILD_KIND,
// and the fccompile_* slot binary name (an installed slot
// binary must be indistinguishable from stock, including
// bare -ver/-h delegation) select wrapper mode; dev CLI argv
// (incl. -editor and other dev-only flags, which override the
// name rule) does not. The bare fccompile.exe name deliberately
// does not select slot mode by itself: it is also the dev
// binary's installed name, so only slot argv/env select there.
func TestIsSlotInvocation(t *testing.T) {
	cases := []struct {
		name  string
		argv0 string
		args  []string
		env   string
		want  bool
	}{
		{"dev compile", "fccompile.exe", []string{"-i", "Assets", "-o", "out"}, "", false},
		{"dev editor flag", "fccompile.exe", []string{"-i", "Assets", "-o", "out", "-editor", "egen"}, "", false},
		{"dev cache subcommand", "fccompile.exe", []string{"cache", "stats"}, "", false},
		{"slot stock argv", "fccompile.exe", []string{"-i", "Assets", "-o", "out", "-e", "egen", "-s", "sym.json", "-g"}, "", true},
		{"slot equals form", "fccompile.exe", []string{"-i=Assets", "-o=out", "-s=sym.json"}, "", true},
		{"slot bnd flag", "fccompile.exe", []string{"-i", "Assets", "-bnd", "x"}, "", true},
		{"slot via env kind", "fccompile.exe", []string{"-i", "Assets", "-o", "out"}, "preview", true},
		{"external name -ver", "fccompile_external.exe", []string{"-ver"}, "", true},
		{"external name --version", "fccompile_external.exe", []string{"--version"}, "", true},
		{"external name -v", "fccompile_external.exe", []string{"-v"}, "", true},
		{"external name -h", "fccompile_external.exe", []string{"-h"}, "", true},
		{"external name dev override -editor", "fccompile_external.exe", []string{"-i", "Assets", "-o", "out", "-editor", "egen"}, "", false},
		{"external name dev override -release", "fccompile_external.exe", []string{"-i", "Assets", "-release", "rel"}, "", false},
		{"bare dev name -ver", "fccompile.exe", []string{"-ver"}, "", false},
		{"dev binary name -ver", "fccompiler.exe", []string{"-ver"}, "", false},
		{"dev test subcommand", "fccompile.exe", []string{"test", "-i", "Assets", "-o", "out"}, "", false},
		{"external name test subcommand dev", "fccompile_external.exe", []string{"test", "-i", "Assets", "-o", "out"}, "", false},
	}
	for _, tc := range cases {
		if tc.env != "" {
			t.Setenv("FCC_BUILD_KIND", tc.env)
		}
		if got := isSlotInvocation(tc.argv0, tc.args); got != tc.want {
			t.Errorf("%s: isSlotInvocation(%q, %v) = %v, want %v", tc.name, tc.argv0, tc.args, got, tc.want)
		}
		t.Setenv("FCC_BUILD_KIND", "")
	}
	// wrap subcommand dispatch reaches the wrapper (stock
	// discovery fails hermetically without any stock binary:
	// point every discovery root at temp dirs).
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("FC_WRAP_STOCK_EXE", "")
	t.Setenv("CRAFTLAND_STOCK_RELEASE", "")
	var stdout, stderr bytes.Buffer
	code := run("fccompile_external.exe", []string{"wrap", "-i", t.TempDir(), "-o", t.TempDir()}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "stock") {
		t.Errorf("wrap dispatch: code=%d stderr=%q, want wrapper stock-not-found path", code, stderr.String())
	}
	// Bare -ver under the slot binary name must reach the
	// wrapper's stock delegation (stock-not-found hermetically),
	// not fall into the dev CLI usage path.
	stdout.Reset()
	stderr.Reset()
	code = run("fccompile_external.exe", []string{"-ver"}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "stock compiler not found") {
		t.Errorf("external-name -ver dispatch: code=%d stderr=%q, want wrapper delegation path", code, stderr.String())
	}
}

// The binary wiring itself (real compiles) is covered end-to-end
// by the session real-project harness; here we pin the exit-code
// contract of the flag/release failure paths hermetically.
func TestRunUsageAndReleaseErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run("fccompile.exe", nil, &stdout, &stderr); code != 2 {
		t.Errorf("run without -i/-o = %d, want usage exit 2 (stderr: %s)", code, stderr.String())
	}

	stderr.Reset()
	root := t.TempDir()
	code := run("fccompile.exe", []string{
		"-i", filepath.Join(root, "Assets"),
		"-o", filepath.Join(root, "out"),
		"-release", filepath.Join(root, "no-such-release"),
	}, &stdout, &stderr)
	if code != 1 {
		t.Errorf("run with missing release = %d, want failure exit 1 (stderr: %s)", code, stderr.String())
	}
	if !bytes.Contains(stderr.Bytes(), []byte("stock release not found")) {
		t.Errorf("stderr should name the missing release, got: %s", stderr.String())
	}
}

// Cache CLI: stats on an empty root, then purge removes an
// aged entry through the same run() dispatch the binary uses.
func TestRunCacheStatsPurge(t *testing.T) {
	root := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := run("fccompile.exe", []string{"cache", "stats", "-root", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("cache stats = %d (stderr: %s)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "cache: 0 entries, 0 bytes") {
		t.Errorf("stats output = %q", stdout.String())
	}

	store, err := blobstore.Open(blobstore.DefaultPolicy(root))
	if err != nil {
		t.Fatal(err)
	}
	key := blobstore.DiskCacheKey("test-v1", "aged")
	if err := store.Put(key, []byte("data")); err != nil {
		t.Fatal(err)
	}
	blobPath := filepath.Join(root, "blobs", key[:2], key[2:]+".bin")
	past := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(blobPath, past, past); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run("fccompile.exe", []string{"cache", "purge", "-root", root, "-max-age-days", "1"}, &stdout, &stderr); code != 0 {
		t.Fatalf("cache purge = %d (stderr: %s)", code, stderr.String())
	}
	if _, ok := store.Get(key); ok {
		t.Error("purged aged entry must miss")
	}
	if !strings.Contains(stdout.String(), "cache: 0 entries, 0 bytes") {
		t.Errorf("post-purge stats = %q", stdout.String())
	}
}
