package archguard_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoStringAnyMaps(t *testing.T) {
	// Allowlist: toolchain/editor.go walks EditorGenSymbol.json as
	// generic JSON to compute the stable/volatile fingerprint
	// projection (V1 SymbolFingerprintParts semantics). Its output
	// is a digest string, never a semantic lookup; every other
	// package must stay free of stringly any-maps.
	allowAnyMap := map[string]bool{
		"internal/toolchain/editor.go": true,
	}
	root := moduleRoot(t)
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		if allowAnyMap[rel(root, path)] {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		s := string(b)
		for _, banned := range []string{"map[string]any", "map[string]interface{}", "map[string][]any", "map[string][]interface{}"} {
			if strings.Contains(s, banned) {
				t.Errorf("%s: forbidden stringly any-map (%s)", rel(root, path), banned)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCorePackagesNoDirectIO(t *testing.T) {
	root := moduleRoot(t)
	core := map[string]bool{
		"contract": true, "dialect": true, "frontend/ast": true, "frontend/lexer": true, "frontend/parser": true,
		"sema": true, "ir": true, "lower": true, "emit": true, "assembly": true, "validate": true,
	}
	forbiddenImports := []string{"\"os\"", "\"os/exec\"", "\"net\"", "\"net/http\"", "\"syscall\""}
	forbiddenCalls := []string{"os.Getenv(", "os.ReadFile(", "os.WriteFile(", "exec.Command("}
	for pkg := range core {
		dir := filepath.Join(root, "internal", filepath.FromSlash(pkg))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", pkg, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			s := string(b)
			for _, imp := range forbiddenImports {
				if strings.Contains(s, imp) {
					t.Errorf("%s: forbidden import %s in pure core package", rel(root, path), imp)
				}
			}
			for _, call := range forbiddenCalls {
				if strings.Contains(s, call) {
					t.Errorf("%s: forbidden call %s in pure core package", rel(root, path), call)
				}
			}
		}
	}
}

// TestFrontendSemaFileSizes guards the Phase-A split discipline:
// no single file in frontend/sema may grow back into a monolith.
// The two sema files predating this guard are ratcheted at their
// current sizes (split scheduled in PLAN-P5 Phase C); they must
// not grow, and the entry is removed when the split lands.
func TestFrontendSemaFileSizes(t *testing.T) {
	const maxLines = 800
	ratchet := map[string]int{
		// Bumped once at the P5.0.4 checker-corpus gate (both
		// projects at 0 diagnostics); the split into
		// check_stmt/check_expr/check_call and
		// registry_build/resolve files is a Phase E prerequisite
		// (PLAN-P5 Phase C debt) and must remove these entries.
		"internal/sema/check.go":    1362,
		"internal/sema/registry.go": 1226,
	}
	root := moduleRoot(t)
	for _, sub := range []string{"internal/frontend", "internal/sema"} {
		err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(sub)), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			limit := maxLines
			if r, ok := ratchet[rel(root, path)]; ok {
				limit = r
			}
			if lines := strings.Count(string(b), "\n"); lines > limit {
				t.Errorf("%s: %d lines exceeds %d-line limit; split the file", rel(root, path), lines, limit)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	// internal/archguard -> module root
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func rel(root, path string) string {
	r, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(r)
}
