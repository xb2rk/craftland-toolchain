package sema

import (
	"testing"

	"craftland/compiler-v2.5/internal/source"
)

func TestCheckHeaderFile(t *testing.T) {
	gen := testGen(t, map[string]string{"Game.fcc": "func Foo(x int) int\n"})
	_, _ = Check(gen, []source.File{srcFile(1, "types.fcc", "define MyInt : int\nalias Num = int\nenum E {\n  A = 1\n}\nfunc Bar(x int) int\n")})
}
