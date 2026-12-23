// Package testenv is the single home for shared test infrastructure
// (repo/fixture roots, temp project builders). Test helpers used by
// only one package belong in that package's _test.go files instead —
// this package exists so cross-package tests share one implementation
// instead of copying path logic per package.
package testenv

import (
	"os"
	"path/filepath"
	"testing"
)

// RepoRoot finds the repository root by walking up to go.work.
func RepoRoot(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(abs, "go.work")); err == nil {
			return abs
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			t.Fatal("go.work not found walking up from test dir")
		}
		abs = parent
	}
}

// FixtureRoot returns the v1 corpus/fixture tree used as shared
// behavioural evidence during the v2 bring-up (compiler/testdata).
// V2-native fixtures will live under compiler2/testdata once the
// frontend lands; behavioural evidence itself is shared on purpose.
func FixtureRoot(t *testing.T, name string) string {
	t.Helper()
	root := filepath.Join(RepoRoot(t), "compiler", "testdata", "fixtures", name)
	if _, err := os.Stat(root); err != nil {
		t.Fatal(err)
	}
	return root
}

// CorpusRoot returns the shared parity corpus directory.
func CorpusRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(RepoRoot(t), "compiler", "testdata", "corpus")
	if _, err := os.Stat(root); err != nil {
		t.Fatal(err)
	}
	return root
}

// WriteFile writes a slash-relative file under root, creating parents.
func WriteFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
