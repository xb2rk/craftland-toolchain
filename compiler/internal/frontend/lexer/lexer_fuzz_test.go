package lexer

import "testing"

func FuzzLex(f *testing.F) {
	seeds := []string{
		"",
		"graph G { }",
		"var x int = 1\nreturn x",
		"\"hello\" `raw` 'c' #FF00AA 0x1.fp2 1_000",
		"a <<= b >>= c := d",
		"/* comment */ // line\nx",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		// Must not panic.
		_, _ = Lex(1, "fuzz.fcg", src, nil)
	})
}
