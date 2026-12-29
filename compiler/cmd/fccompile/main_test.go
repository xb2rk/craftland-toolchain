package main

import (
	"bytes"
	"path/filepath"
	"testing"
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
