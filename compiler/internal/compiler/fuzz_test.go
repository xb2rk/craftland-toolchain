package compiler

import (
	"os"
	"path/filepath"
	"testing"
)

func FuzzLexerParser(f *testing.F) {
	for _, fixture := range []string{"Lib.fcg", "Comp.fcc", "Broken.fcg"} {
		dir := "mini"
		if fixture == "Broken.fcg" {
			dir = "invalid"
		}
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", dir, "Assets", fixture))
		if err != nil {
			continue
		}
		f.Add(data)
	}
	f.Add([]byte(""))
	f.Add([]byte("static graph G { func F() { var x int = 0 } }"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4096 {
			t.Skip("keep parser fuzz inputs bounded")
		}
		root, toks, errs := parsePositioned(string(data))
		_ = errs
		if root != nil {
			root.FirstToken()
			for _, tok := range toks {
				if tok.Line < 0 {
					t.Fatalf("negative token line: %+v", tok)
				}
			}
		}
	})
}
