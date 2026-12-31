package sema

import (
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
