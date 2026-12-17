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
