package sema

import (
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// FuzzCheckNoPanic: arbitrary source bytes (mostly parser
// recovery shapes) through parse + registry build + the
// checker must never panic. Diagnostics are fine — the
// checker consumes recovered ASTs, so nil parts and odd
// shapes are part of its contract.
func FuzzCheckNoPanic(f *testing.F) {
	seeds := []string{
		"",
		"static graph G { func Run() int { return 1 } }",
		"static graph G { func Run() { var x = a.b.c(1) as int } }",
		"static graph G { func Run() { var m Map<string, List<int>> = Map<string, List<int>>{\"a\": List<int>{1}} } }",
		"static graph G { func Run() { switch x { case 1: break default: } } }",
		"tuple T { A int = B } static graph G { func Run() T { return T{} } }",
		"static graph G { func Run() { var f func(int) int = func(x int) int { return x } } }",
		"static graph G { func Run() { for k, v in m { break } } }",
		"enum E { A = 1 B } static graph G { func Run() E { return E.A } }",
		"static graph G { func Run() { x += y[\"k\"].Field } }",
		// Adversarial shapes: encoding edges, deep (but
		// bounded) nesting, giant literals, broken escapes,
		// cast chains, nested anon funcs.
		"\ufeffstatic graph G {\r\n  func Run() int {\r\n    return 1\r\n  }\r\n}\r\n",
		"// comment \u00e9\u4e2d\u6587 \U0001f600\nstatic graph G { func Run() { var caf\u00e9 int = 1 } }",
		"static graph G { func Run() { var s string = \"bad \\q \\x escape\" } }",
		"static graph G { func Run() { var s string = `unterminated raw",
		"static graph G { func Run(x int) { var y = x as int as float as string as object } }",
		"static graph G { func Run() { var f = func(a int) func(int) int { return func(b int) int { return a + b } } } }",
		"static graph G { func Run() { var x int = " + strings.Repeat("9", 500) + " } }",
		"static graph G { func Run() int { return " + strings.Repeat("(", 150) + "1" + strings.Repeat(")", 150) + " } }",
		"static graph G { func Run() { var x = a" + strings.Repeat(".b", 200) + " } }",
		"static graph G { func Run() { var x = - - - -x } }",
		"static graph G { func Run() { switch { case true: fallthrough case false: } } }",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		bag := &contract.Bag{}
		file := parser.ParseFile(source.File{ID: 1, Path: "Assets/Fuzz.fcg", Bytes: src}, bag)
		if file == nil {
			return
		}
		reg := Build([]*ast.File{file}, nil, nil, nil)
		_ = CheckProgram(reg, []*ast.File{file}, PlatformGate{})
	})
}
