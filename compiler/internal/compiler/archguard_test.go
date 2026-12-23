package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Architecture guards for the Core Rewrite (plan R0). Each guard pins
// one invariant from AGENTS.md so regressions fail loudly instead of
// silently reintroducing the debt classes being rewritten away.
// Guards may only be tightened as rewrite tasks land; loosening one
// requires amending the plan first (see AGENTS.md).

func walkProdGo(t *testing.T, root string, skip func(rel string) bool) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		if skip != nil && skip(rel) {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func repoRootForGuard(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// TestArchGuardPureStagesDoNotReadDisk: parser/bind/emit are pure
// stages — bytes come from source.Manager/toolchain, never from disk.
func TestArchGuardPureStagesDoNotReadDisk(t *testing.T) {
	compilerRoot := filepath.Join(repoRootForGuard(t), "compiler")
	for _, stage := range []string{"internal/parser", "internal/bind", "internal/emit"} {
		skipANTLR := func(rel string) bool {
			return strings.HasPrefix(rel, "gen/") || strings.HasPrefix(rel, "antlr/") || strings.HasPrefix(rel, "lexer/") || strings.HasPrefix(rel, "antlroracle/")
		}
		for _, f := range walkProdGo(t, filepath.Join(compilerRoot, filepath.FromSlash(stage)), skipANTLR) {
			if strings.Contains(readFile(t, f), "os.ReadFile") {
				t.Errorf("%s: pure stage must not read disk (bytes come from source.Manager)", f)
			}
		}
	}
}

// TestArchGuardNoNewANTLRImporters: ANTLR may only be imported by the
// legacy builder/oracle packages. The allowlist shrinks to empty when
// R3 moves ANTLR to lab/antlr-oracle; adding a new importer fails here.
func TestArchGuardNoNewANTLRImporters(t *testing.T) {
	compilerRoot := filepath.Join(repoRootForGuard(t), "compiler")
	allowed := map[string]bool{
		"internal/syntax":             true,
		"internal/parser/antlroracle": true,
		"internal/parser/gen":         true,
		"internal/parser/lexer":       true,
		"internal/parser/antlr":       true,
	}
	err := filepath.WalkDir(compilerRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		src := readFile(t, path)
		for _, bad := range []string{"/internal/parser/antlr\"", "/internal/parser/gen\"", "/internal/parser/lexer\""} {
			if strings.Contains(src, bad) {
				rel, rerr := filepath.Rel(compilerRoot, filepath.Dir(path))
				if rerr != nil {
					t.Fatal(rerr)
				}
				pkg := filepath.ToSlash(rel)
				if !allowed[pkg] {
					t.Errorf("%s: package %s imports ANTLR (%s); only legacy builder/oracle packages may", path, pkg, bad)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestArchGuardNoSharedUtilDirs: shared test infra lives in
// internal/testenv only (AGENTS.md D6). A new shared/util directory is
// how junk-drawer helpers start.
func TestArchGuardNoSharedUtilDirs(t *testing.T) {
	root := repoRootForGuard(t)
	for _, p := range []string{
		"shared", "util",
		"compiler/shared", "compiler/util",
		"compiler/internal/shared", "compiler/internal/util",
		"asar/shared", "asar/util",
	} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err == nil {
			t.Errorf("%s exists: shared test infra belongs in compiler/internal/testenv (see AGENTS.md)", p)
		}
	}
}

// TestArchGuardBackendTestsNoBrittleCorpusPath: backend tests must
// resolve corpus via testenv.CorpusRoot, not a depth-fragile relative
// path (the bug fixed in Task 0).
func TestArchGuardBackendTestsNoBrittleCorpusPath(t *testing.T) {
	backendDir := filepath.Join(repoRootForGuard(t), "compiler", "backend")
	entries, err := os.ReadDir(backendDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		src := readFile(t, filepath.Join(backendDir, e.Name()))
		if strings.Contains(src, `"..", "..", "testdata"`) {
			t.Errorf("backend/%s: brittle ../../testdata path; use testenv.CorpusRoot/FixtureRoot", e.Name())
		}
	}
}
