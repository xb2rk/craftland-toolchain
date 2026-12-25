package config_test

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

var importRe = regexp.MustCompile(`"craftland/compiler-v2/([^"]+)"`)

// allowedEdges locks the package DAG. Only leaf packages have no edges;
// every new cross-package dependency must amend this table with a reason.
var allowedEdges = map[string]map[string]bool{
	"contract": {},
	"config":   {},
	"diag":     {"contract": true},
	"dialect":  {"contract": true},
}

var forbiddenCorePatterns = []string{
	`map[string][]any`,
	`map[int][]any`,
	`os.Getenv(`,
	`os.ReadFile(`,
}

func compilerV2Root(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), ".."))
}

func TestArchGuardNoAmbientEnvOrDiskInCore(t *testing.T) {
	root := compilerV2Root(t)
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		pkg := filepath.ToSlash(rel)
		if pkg == "cmd" || strings.HasPrefix(pkg, "cmd/") {
			return nil // adapters may read env/argv
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		src := string(raw)
		for _, pat := range forbiddenCorePatterns {
			if strings.Contains(src, pat) {
				t.Errorf("%s: forbidden core pattern %q", path, pat)
			}
		}
		allowed, known := allowedEdges[pkg]
		if !known {
			t.Errorf("%s: package %q missing from DAG allowlist", path, pkg)
			return nil
		}
		for _, m := range importRe.FindAllStringSubmatch(src, -1) {
			if !allowed[m[1]] {
				t.Errorf("%s: import %q not allowed for %s (DAG law)", path, m[1], pkg)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
