package session

import (
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// TestInterfaceDigestStability pins the L2 key contract:
// func-body edits (incl. comments inside bodies and
// between decls) leave the interface digest unchanged;
// signature, field-init and decorator edits bust it.
func TestInterfaceDigestStability(t *testing.T) {
	digest := func(src string) string {
		t.Helper()
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: 1, Path: "A.fcg", Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse: %v (%v)", src, bag.Items())
		}
		return interfaceDigest([]*ast.File{f}, map[string][]byte{"A.fcg": []byte(src)})
	}
	base := "static graph G {\n  X int = 1\n  func F(a int) int {\n    return a + 1\n  }\n}\n"
	baseD := digest(base)
	cases := []struct {
		name string
		src  string
		same bool
	}{
		{"body literal edit", "static graph G {\n  X int = 1\n  func F(a int) int {\n    return a + 2\n  }\n}\n", true},
		{"comment in body", "static graph G {\n  X int = 1\n  func F(a int) int {\n    // hi\n    return a + 1\n  }\n}\n", true},
		{"comment between decls", "static graph G {\n  X int = 1\n  // hi\n  func F(a int) int {\n    return a + 1\n  }\n}\n", true},
		{"comment at file end", base + "// tail\n", true},
		{"param type change", "static graph G {\n  X int = 1\n  func F(a string) int {\n    return 1\n  }\n}\n", false},
		{"result type change", "static graph G {\n  X int = 1\n  func F(a int) string {\n    return \"x\"\n  }\n}\n", false},
		{"field init change", "static graph G {\n  X int = 2\n  func F(a int) int {\n    return a + 1\n  }\n}\n", false},
		{"field type change", "static graph G {\n  X string = \"s\"\n  func F(a int) int {\n    return a + 1\n  }\n}\n", false},
		{"added param", "static graph G {\n  X int = 1\n  func F(a int, b int) int {\n    return a + 1\n  }\n}\n", false},
		{"decorator added", "[platform_server]\nstatic graph G {\n  X int = 1\n  func F(a int) int {\n    return a + 1\n  }\n}\n", false},
	}
	for _, tc := range cases {
		got := digest(tc.src)
		if tc.same && got != baseD {
			t.Errorf("%s: digest changed, want stable", tc.name)
		}
		if !tc.same && got == baseD {
			t.Errorf("%s: digest unchanged, want bust", tc.name)
		}
	}
}
