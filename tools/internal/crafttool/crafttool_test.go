package crafttool

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseGoWork(t *testing.T) {
	const sample = `go 1.27.5

use (
	./compiler
	./tools // inline comment
)
use ./wrapper
`
	got, err := parseGoWork(sample)
	if err != nil {
		t.Fatalf("parseGoWork: %v", err)
	}
	want := []string{"compiler", "tools", "wrapper"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("parseGoWork = %v, want %v", got, want)
	}
}

func TestParseGoWorkEmpty(t *testing.T) {
	if _, err := parseGoWork("go 1.27.5\n"); err == nil {
		t.Fatal("parseGoWork: expected error for empty workspace")
	}
}

func TestRunVersionFromRepo(t *testing.T) {
	var out bytes.Buffer
	code := Run([]string{"version"}, &out, &out)
	if code != 0 {
		t.Fatalf("Run(version) = %d, output: %s", code, out.String())
	}
	want, err := os.ReadFile(filepath.Join("..", "..", "..", "VERSION"))
	if err != nil {
		t.Fatalf("read VERSION: %v", err)
	}
	if !strings.Contains(out.String(), strings.TrimSpace(string(want))) {
		t.Fatalf("version output %q does not contain %q", out.String(), strings.TrimSpace(string(want)))
	}
}

func TestRunHelp(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Run([]string{"help"}, &out, &errOut); code != 0 {
		t.Fatalf("Run(help) = %d, stderr: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "crafttool") {
		t.Fatalf("help output missing usage: %q", out.String())
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Run([]string{"nope"}, &out, &errOut); code != 2 {
		t.Fatalf("Run(nope) = %d, want 2", code)
	}
}

func TestRunVerifyUnknownFlag(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Run([]string{"verify", "--nope"}, &out, &errOut); code != 2 {
		t.Fatalf("Run(verify --nope) = %d, want 2", code)
	}
}

func TestRunBenchParityCacheHelpAndUsage(t *testing.T) {
	for _, command := range []string{"bench", "parity"} {
		var out, errOut bytes.Buffer
		if code := Run([]string{command, "--help"}, &out, &errOut); code != 0 {
			t.Fatalf("Run(%s --help) = %d, stderr: %s", command, code, errOut.String())
		}
	}
	var out, errOut bytes.Buffer
	if code := Run([]string{"cache"}, &out, &errOut); code != 2 {
		t.Fatalf("Run(cache) = %d, want 2", code)
	}
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"cache", "nope"}, &out, &errOut); code != 2 {
		t.Fatalf("Run(cache nope) = %d, want 2", code)
	}
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"cache", "prune"}, &out, &errOut); code != 2 {
		t.Fatalf("Run(cache prune missing max-bytes) = %d, want 2", code)
	}
	// The cache command delegates to `fccompile cache`
	// (maintain maps to purge). Root is a temp dir so the
	// delegation runs hermetically.
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"cache", "maintain", "--root", t.TempDir(), "--max-bytes", "0"}, &out, &errOut); code != 0 {
		t.Fatalf("Run(cache maintain) = %d, stderr: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "cache:") {
		t.Fatalf("Run(cache maintain) output = %q, want fccompile cache stats line", out.String())
	}
	if code := Run([]string{"cache", "maintain", "--root", t.TempDir(), "--log-max-bytes", "1"}, &out, &errOut); code != 2 {
		t.Fatalf("Run(cache maintain --log-max-bytes) = %d, want 2 (unsupported)", code)
	}
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"cache", "--help"}, &out, &errOut); code != 0 {
		t.Fatalf("Run(cache --help) = %d, want 0", code)
	}
}

func TestMergeEnvReplacesKeys(t *testing.T) {
	merged := mergeEnv([]string{"PATH=x", "FC_TEST_PROJECT=old", "KEEP=1"}, []string{"FC_TEST_PROJECT=new", "FC_TEST_EDITORGEN=eg"})
	counts := map[string]int{}
	for _, item := range merged {
		parts := strings.SplitN(item, "=", 2)
		if len(parts) == 2 {
			counts[parts[0]]++
		}
	}
	if counts["FC_TEST_PROJECT"] != 1 || counts["FC_TEST_EDITORGEN"] != 1 || counts["KEEP"] != 1 || counts["PATH"] != 1 {
		t.Fatalf("merged env = %v", merged)
	}
	root := t.TempDir()
	if got := absFrom(root, "Assets"); got != filepath.Join(root, "Assets") {
		t.Fatalf("absFrom relative = %q", got)
	}
	abs := filepath.Join(root, "other", "Assets")
	if got := absFrom(root, abs); got != abs {
		t.Fatalf("absFrom absolute = %q", got)
	}
}

func TestNormalizeInventoryIgnoresPadding(t *testing.T) {
	padded := "| ID | Status |\n| --- | --- |\n| a | production |\n"
	raw := "| ID | Status |\n|---|---|\n| a | production |\n\n"
	if normalizeInventory(padded) != normalizeInventory(raw) {
		t.Fatal("padding-only difference must normalize away")
	}
	if normalizeInventory(raw) == normalizeInventory("| ID | Status |\n| a | trial |\n") {
		t.Fatal("content difference must not normalize away")
	}
}
