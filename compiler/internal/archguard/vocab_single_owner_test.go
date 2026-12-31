package archguard_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestVocabularySingleOwner is the Phase 8R Inc8 ratchet: the
// shared language enums (operators, generic family, alias op,
// header kind) are defined exactly once, in dialect/vocab.go.
// frontend/ast and ir re-export them as aliases; a mirrored
// `type X uint8` definition anywhere else is the pre-Inc8 rot
// (assignBaseTable/familyName mirrors) returning.
func TestVocabularySingleOwner(t *testing.T) {
	names := map[string]bool{
		"BinaryOp": true, "UnaryOp": true, "AssignOp": true,
		"GenericFamily": true, "AliasOp": true, "HeaderKind": true,
	}
	root := filepath.Join("..", "..")
	defs := map[string][]string{}
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		fset := token.NewFileSet()
		f, perr := parser.ParseFile(fset, p, nil, 0)
		if perr != nil {
			return perr
		}
		base := filepath.Base(p)
		if base == "vocab.go" && strings.Contains(filepath.ToSlash(p), "internal/dialect/") {
			return nil
		}
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts := spec.(*ast.TypeSpec)
				if names[ts.Name.Name] {
					if _, isUint8 := ts.Type.(*ast.Ident); isUint8 {
						defs[ts.Name.Name] = append(defs[ts.Name.Name], filepath.ToSlash(p))
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, where := range defs {
		t.Errorf("%s redefined as uint8 enum at %v; canonical definition lives in dialect/vocab.go (Phase 8R Inc8)", name, where)
	}
}
