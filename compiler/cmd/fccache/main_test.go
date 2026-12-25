package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunUsageAndErrors(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(nil, mapEnv(nil), &out, &errOut); code != 2 {
		t.Fatalf("run(no args) = %d, want 2", code)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"unknown"}, mapEnv(nil), &out, &errOut); code != 2 {
		t.Fatalf("run(unknown) = %d, want 2", code)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"prune"}, mapEnv(nil), &out, &errOut); code != 2 {
		t.Fatalf("run(prune without max-bytes) = %d, want 2", code)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"stats", "--help"}, mapEnv(nil), &out, &errOut); code != 0 {
		t.Fatalf("run(stats --help) = %d, want 0", code)
	}
}

func TestRunStatsCleanPruneEmptyRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "cache")
	for _, args := range [][]string{
		{"stats", "-root", root},
		{"clean", "-root", root},
		{"prune", "-root", root, "-max-bytes", "0"},
		{"maintain", "-root", root, "-max-bytes", "0"},
	} {
		var out, errOut bytes.Buffer
		if code := run(args, mapEnv(nil), &out, &errOut); code != 0 {
			t.Fatalf("run(%v) = %d, stderr: %s", args, code, errOut.String())
		}
		if !strings.Contains(out.String(), "root=") {
			t.Fatalf("run(%v) output = %q", args, out.String())
		}
	}
}

func mapEnv(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}
