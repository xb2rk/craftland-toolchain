package compiler

import (
	goparser "go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// TestRepoGuardsStdlibAndSingleCodec enforces the R1 repository rules:
// Go units stay stdlib-only, compwire is the only wire codec, and the
// dialect has one embedded profiles.json.
func TestRepoGuardsStdlibAndSingleCodec(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	var profileFiles []string
	wireMarkers := []string{
		"func ParseFields(",
		"func DecodeMsg(",
		"func EncodeMsg(",
		"var Schemas = map[",
		"type RawField struct",
	}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "evidence", "corpus":
				return fs.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if filepath.Base(path) == "profiles.json" {
			profileFiles = append(profileFiles, rel)
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		file, err := goparser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		for _, imp := range file.Imports {
			importPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			if strings.HasPrefix(importPath, "craftland/") {
				continue
			}
			first := strings.Split(importPath, "/")[0]
			if strings.Contains(first, ".") {
				t.Errorf("%s imports non-stdlib package %q", rel, importPath)
			}
		}
		if strings.HasSuffix(path, "_test.go") || strings.HasPrefix(rel, "compiler/internal/compwire/") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, marker := range wireMarkers {
			if strings.Contains(string(data), marker) {
				t.Errorf("%s defines duplicate wire codec marker %q", rel, marker)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(profileFiles) != 1 || profileFiles[0] != "compiler/internal/dialect/profiles.json" {
		t.Fatalf("dialect profiles = %v, want only compiler/internal/dialect/profiles.json", profileFiles)
	}
	for _, mod := range []string{"compiler", "tools"} {
		data, err := os.ReadFile(filepath.Join(root, mod, "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "require") {
			t.Fatalf("%s/go.mod declares a Go dependency; stdlib-only requires an ADR", mod)
		}
		if _, err := os.Stat(filepath.Join(root, mod, "go.sum")); err == nil {
			t.Fatalf("%s/go.sum exists; stdlib-only requires an ADR", mod)
		}
	}
}

// TestRepoGuardsImportDAG locks the compiler import DAG (D-047). Every
// craftland/compiler import edge must appear in allowed below; a new edge,
// a new package, or a stale allowlist entry (edge no longer used) fails.
// Test files are exempt: go test packages may import adapters freely.
func TestRepoGuardsImportDAG(t *testing.T) {
	const modulePath = "craftland/compiler"
	allowed := map[string][]string{
		modulePath + "/contract": {},
		modulePath + "/cache":    {modulePath + "/contract", modulePath + "/internal/filelock", modulePath + "/internal/parallel"},
		modulePath + "/backend": {
			modulePath + "/contract",
			modulePath + "/internal/alloc",
			modulePath + "/internal/blobcodec",
			modulePath + "/internal/incremental",
			modulePath + "/internal/parallel",
			modulePath + "/internal/bind",
			modulePath + "/internal/compiler",
			modulePath + "/internal/compwire",
			modulePath + "/internal/dialect",
			modulePath + "/internal/emit",
			modulePath + "/internal/generation",
			modulePath + "/internal/loader",
			modulePath + "/internal/snapshot",
			modulePath + "/internal/syntax",
		},
		modulePath + "/cmd/fccompiler": {modulePath + "/internal/studiowrap"},
		modulePath + "/internal/studiowrap": {
			modulePath + "/backend",
			modulePath + "/cache",
			modulePath + "/contract",
			modulePath + "/internal/filelock",
			modulePath + "/internal/parallel",
			modulePath + "/internal/source",
		},
		modulePath + "/cmd/fccache":       {modulePath + "/cache"},
		modulePath + "/internal/compwire": {},
		modulePath + "/internal/source":   {},
		modulePath + "/internal/pathutil": {},
		modulePath + "/internal/parallel": {},
		modulePath + "/internal/filelock": {},
		modulePath + "/internal/syntax": {
			modulePath + "/internal/parser/antlr",
			modulePath + "/internal/parser/gen",
		},
		modulePath + "/internal/parser": {
			modulePath + "/internal/syntax",
		},
		modulePath + "/internal/parser/antlroracle": {
			modulePath + "/internal/parser/antlr",
			modulePath + "/internal/parser/gen",
			modulePath + "/internal/parser/lexer",
		},
		modulePath + "/internal/parser/antlr": {},
		modulePath + "/internal/parser/gen":   {modulePath + "/internal/parser/antlr"},
		modulePath + "/internal/parser/lexer": {modulePath + "/internal/parser/antlr"},
		modulePath + "/internal/generation": {
			modulePath + "/internal/compwire",
			modulePath + "/internal/parser",
			modulePath + "/internal/pathutil",
			modulePath + "/internal/syntax",
		},
		modulePath + "/internal/dialect":  {modulePath + "/internal/generation"},
		modulePath + "/internal/snapshot": {modulePath + "/contract", modulePath + "/internal/dialect", modulePath + "/internal/generation", modulePath + "/internal/loader", modulePath + "/internal/parallel", modulePath + "/internal/source"},
		modulePath + "/internal/validate": {modulePath + "/contract", modulePath + "/internal/compwire", modulePath + "/internal/generation"},
		modulePath + "/internal/testenv": {
			modulePath + "/contract",
			modulePath + "/internal/dialect",
			modulePath + "/internal/generation",
			modulePath + "/internal/snapshot",
		},
		modulePath + "/internal/loader": {
			modulePath + "/contract",
			modulePath + "/internal/alloc",
			modulePath + "/internal/blobcodec",
			modulePath + "/internal/carrier",
			modulePath + "/internal/generation",
			modulePath + "/internal/parser",
			modulePath + "/internal/source",
			modulePath + "/internal/syntax",
		},
		modulePath + "/internal/alloc": {
			modulePath + "/internal/syntax",
		},
		modulePath + "/internal/incremental": {
			modulePath + "/internal/alloc",
			modulePath + "/internal/blobcodec",
			modulePath + "/internal/emit",
			modulePath + "/internal/syntax",
		},
		modulePath + "/internal/bind": {
			modulePath + "/internal/alloc",
			modulePath + "/internal/carrier",
			modulePath + "/internal/compwire",
			modulePath + "/internal/dialect",
			modulePath + "/internal/ir",
			modulePath + "/internal/loader",
			modulePath + "/internal/syntax",
		},
		modulePath + "/internal/emit": {
			modulePath + "/contract",
			modulePath + "/internal/alloc",
			modulePath + "/internal/bind",
			modulePath + "/internal/blobcodec",
			modulePath + "/internal/carrier",
			modulePath + "/internal/compwire",
			modulePath + "/internal/dialect",
			modulePath + "/internal/generation",
			modulePath + "/internal/loader",
			modulePath + "/internal/parallel",
			modulePath + "/internal/parser",
			modulePath + "/internal/syntax",
		},
		modulePath + "/internal/carrier": {
			modulePath + "/internal/alloc",
			modulePath + "/internal/compwire",
			modulePath + "/internal/dialect",
			modulePath + "/internal/syntax",
		},
		modulePath + "/internal/ir": {
			modulePath + "/internal/alloc",
			modulePath + "/internal/loader",
			modulePath + "/internal/syntax",
		},
		modulePath + "/internal/blobcodec": {
			modulePath + "/internal/syntax",
		},
		modulePath + "/internal/compiler": {
			modulePath + "/contract",
			modulePath + "/internal/alloc",
			modulePath + "/internal/bind",
			modulePath + "/internal/blobcodec",
			modulePath + "/internal/carrier",
			modulePath + "/internal/compwire",
			modulePath + "/internal/incremental",
			modulePath + "/internal/dialect",
			modulePath + "/internal/emit",
			modulePath + "/internal/generation",
			modulePath + "/internal/loader",
			modulePath + "/internal/parallel",
			modulePath + "/internal/parser",
			modulePath + "/internal/snapshot",
			modulePath + "/internal/source",
			modulePath + "/internal/syntax",
			modulePath + "/internal/validate",
		},
	}
	allowedSet := make(map[string]map[string]bool, len(allowed))
	for pkg, edges := range allowed {
		allowedSet[pkg] = make(map[string]bool, len(edges))
		for _, e := range edges {
			allowedSet[pkg][e] = true
		}
	}
	root := filepath.Join("..", "..", "..")
	compilerRoot := filepath.Join(root, "compiler")
	seenPkg := map[string]bool{}
	seenEdge := map[string]bool{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(compilerRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "testdata" {
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		dir, err := filepath.Rel(compilerRoot, filepath.Dir(path))
		if err != nil {
			return err
		}
		importer := modulePath
		if dir != "." {
			importer += "/" + filepath.ToSlash(dir)
		}
		seenPkg[importer] = true
		edges, registered := allowedSet[importer]
		if !registered {
			t.Errorf("%s: package %s missing from import DAG allowlist (D-047)", path, importer)
			return nil
		}
		file, err := goparser.ParseFile(fset, path, nil, goparser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range file.Imports {
			importPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			if importPath != modulePath && !strings.HasPrefix(importPath, modulePath+"/") {
				continue
			}
			if importPath == importer {
				t.Errorf("%s: package %s imports itself", path, importer)
				continue
			}
			if !edges[importPath] {
				t.Errorf("%s: import %q not in DAG allowlist for %s (D-047)", path, importPath, importer)
				continue
			}
			seenEdge[importer+" -> "+importPath] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	pkgs := make([]string, 0, len(allowed))
	for pkg := range allowed {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)
	for _, pkg := range pkgs {
		if !seenPkg[pkg] {
			t.Errorf("allowlist package %s has no (non-test) source files", pkg)
		}
		for _, e := range allowed[pkg] {
			if !seenEdge[pkg+" -> "+e] {
				t.Errorf("stale DAG allowlist edge %s -> %s: no file uses it", pkg, e)
			}
		}
	}
}
