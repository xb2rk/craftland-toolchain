package compiler

import (
	goparser "go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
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
	for _, mod := range []string{"compiler", "tools", "wrapper"} {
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
