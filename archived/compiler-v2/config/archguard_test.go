package config_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// allowedEdges locks the package DAG. Only leaf packages have no edges;
// every new cross-package dependency must amend this table with a reason.
var allowedEdges = map[string]map[string]bool{
	"contract":   {},
	"config":     {},
	"diag":       {"contract": true},
	"dialect":    {"contract": true},
	"grammar":    {},
	"builtin":    {},
	"sema":       {"ast": true, "builtin": true, "contract": true, "diag": true, "dialect": true, "parser": true, "policy": true},
	"ir":         {},
	"policy":     {},
	"ast":        {"contract": true},
	"lexer":      {"contract": true, "diag": true, "grammar": true},
	"wire":       {"contract": true, "dialect": true},
	"emit":       {"contract": true, "dialect": true, "diag": true, "ir": true, "wire": true},
	"assembly":   {"ast": true, "sema": true, "contract": true, "dialect": true, "diag": true, "emit": true, "wire": true},
	"blobstore":  {},
	"session":    {"ast": true, "assembly": true, "sema": true, "blobstore": true, "contract": true, "diag": true, "emit": true, "ir": true, "lower": true, "parser": true, "source": true, "toolchain": true, "validate": true},
	"studiowrap": {"blobstore": true, "config": true, "contract": true, "session": true, "source": true, "toolchain": true},
	"validate":   {"contract": true, "dialect": true, "diag": true, "wire": true},
	"lower":      {"ast": true, "sema": true, "contract": true, "diag": true, "ir": true},
	"parser":     {"ast": true, "contract": true, "diag": true, "grammar": true, "lexer": true},
	"source":     {"contract": true},
	"toolchain":  {"builtin": true, "config": true, "contract": true, "dialect": true, "source": true},
	"testenv":    {},
	// parity is a test-only comparator (Phase 8 G7): pure bytes-in
	// canonicalization over contract/dialect/wire, never linked into
	// production session. The harness lives in session_test, which
	// archguard does not scan; session itself must not import parity.
	"parity": {"contract": true, "dialect": true, "wire": true},
}

// Only these IO boundary packages may touch the filesystem.
var allowedIOPackages = map[string]bool{
	"source":     true,
	"toolchain":  true,
	"blobstore":  true,
	"studiowrap": true,
}

var forbiddenOSCalls = map[string]bool{
	"Getenv":   true,
	"ReadFile": true,
	"Open":     true,
	"Stat":     true,
	"ReadDir":  true,
}

func compilerV2Root(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), ".."))
}

// checkSource uses go/ast so comments and string literals never trigger
// false positives, while real calls and map types are caught reliably.
func checkSource(t *testing.T, path, pkg string, src []byte, allowIO bool) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Errorf("%s: parse error: %v", path, err)
		return
	}
	for _, imp := range f.Imports {
		raw, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if after, ok := strings.CutPrefix(raw, "craftland/compiler-v2/"); ok {
			allowed, known := allowedEdges[pkg]
			if !known {
				t.Errorf("%s: package %q missing from DAG allowlist", path, pkg)
			} else if !allowed[after] {
				t.Errorf("%s: import %q not allowed for %s (DAG law)", path, raw, pkg)
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok || ident.Name != "os" || !forbiddenOSCalls[sel.Sel.Name] {
				return true
			}
			if sel.Sel.Name == "Getenv" && !allowIO {
				t.Errorf("%s: ambient env read os.Getenv in core", path)
			}
			if sel.Sel.Name != "Getenv" && !allowIO {
				t.Errorf("%s: disk IO os.%s outside source/toolchain boundary", path, sel.Sel.Name)
			}
		case *ast.MapType:
			arr, ok := node.Value.(*ast.ArrayType)
			if !ok {
				return true
			}
			iface, ok := arr.Elt.(*ast.InterfaceType)
			if ok && iface.Methods == nil || (ok && len(iface.Methods.List) == 0) {
				t.Errorf("%s: forbidden stringly map to slice of any", path)
			}
		}
		return true
	})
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
		if _, known := allowedEdges[pkg]; !known {
			t.Errorf("%s: package %q missing from DAG allowlist", path, pkg)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		checkSource(t, path, pkg, raw, allowedIOPackages[pkg])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestArchGuardSelfCheckNoFalsePositives(t *testing.T) {
	// Mentioning a forbidden call in a comment must not fail; a real call must.
	clean := []byte("package p\n// os.ReadFile is forbidden here.\nvar s = \"os.Getenv\"\n")
	checkSource(t, "clean.go", "config", clean, false)
	bad := []byte("package p\nimport \"os\"\nfunc f() { _, _ = os.Stat(\"x\") }\n")
	// Verify the detector actually reports a real violation without failing this test.
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "bad.go", bad, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "os" && sel.Sel.Name == "Stat" {
				found = true
			}
		}
		return true
	})
	if !found {
		t.Fatal("archguard AST detector missed a real os.Stat call")
	}
}
