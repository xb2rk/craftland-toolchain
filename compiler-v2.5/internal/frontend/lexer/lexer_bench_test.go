package lexer

import "testing"

func BenchmarkLex(b *testing.B) {
	src := []byte(`graph Main {
  var x int = 0
  func Run(a int, b int) int {
    if a < b {
      return a + b * 2
    }
    return b
  }
}`)
	b.ReportAllocs()
	for b.Loop() {
		toks, diags := Lex(1, "bench.fcg", src)
		if len(diags) != 0 || len(toks) == 0 {
			b.Fatalf("diags=%d toks=%d", len(diags), len(toks))
		}
	}
}
