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
