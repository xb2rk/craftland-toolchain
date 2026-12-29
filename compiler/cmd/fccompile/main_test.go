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

// TestIsSlotInvocation pins the unified-binary dispatch: stock
// slot argv (-e/-s/-bnd, separate or = form) and FCC_BUILD_KIND
// select wrapper mode; dev CLI argv (incl. -editor) does not.
func TestIsSlotInvocation(t *testing.T) {
	cases := []struct {
		name string
		args []string
		env  string
		want bool
	}{
		{"dev compile", []string{"-i", "Assets", "-o", "out"}, "", false},
		{"dev editor flag", []string{"-i", "Assets", "-o", "out", "-editor", "egen"}, "", false},
		{"dev cache subcommand", []string{"cache", "stats"}, "", false},
		{"slot stock argv", []string{"-i", "Assets", "-o", "out", "-e", "egen", "-s", "sym.json", "-g"}, "", true},
		{"slot equals form", []string{"-i=Assets", "-o=out", "-s=sym.json"}, "", true},
		{"slot bnd flag", []string{"-i", "Assets", "-bnd", "x"}, "", true},
		{"slot via env kind", []string{"-i", "Assets", "-o", "out"}, "preview", true},
	}
	for _, tc := range cases {
		if tc.env != "" {
			t.Setenv("FCC_BUILD_KIND", tc.env)
		}
		if got := isSlotInvocation(tc.args); got != tc.want {
			t.Errorf("%s: isSlotInvocation(%v) = %v, want %v", tc.name, tc.args, got, tc.want)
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
	code := run([]string{"wrap", "-i", t.TempDir(), "-o", t.TempDir()}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "stock") {
		t.Errorf("wrap dispatch: code=%d stderr=%q, want wrapper stock-not-found path", code, stderr.String())
	}
}

// The binary wiring itself (real compiles) is covered end-to-end
// by the session real-project harness; here we pin the exit-code
// contract of the flag/release failure paths hermetically.
func TestRunUsageAndReleaseErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != 2 {
		t.Errorf("run without -i/-o = %d, want usage exit 2 (stderr: %s)", code, stderr.String())
	}

	stderr.Reset()
	root := t.TempDir()
	code := run([]string{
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

// Phase 9.1a CLI: stats on an empty root, then purge removes an
// aged entry through the same run() dispatch the binary uses.
func TestRunCacheStatsPurge(t *testing.T) {
	root := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := run([]string{"cache", "stats", "-root", root}, &stdout, &stderr); code != 0 {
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
	if code := run([]string{"cache", "purge", "-root", root, "-max-age-days", "1"}, &stdout, &stderr); code != 0 {
		t.Fatalf("cache purge = %d (stderr: %s)", code, stderr.String())
	}
	if _, ok := store.Get(key); ok {
		t.Error("purged aged entry must miss")
	}
	if !strings.Contains(stdout.String(), "cache: 0 entries, 0 bytes") {
		t.Errorf("post-purge stats = %q", stdout.String())
	}
}
