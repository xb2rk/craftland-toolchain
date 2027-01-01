package lexer

import (
	"os"
	"testing"
)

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
	// Pooled buffer across iterations, mirroring parser reuse.
	var buf []Token
	for b.Loop() {
		toks, diags := Lex(1, "bench.fcg", src, buf)
		buf = toks
		if len(diags) != 0 || len(toks) == 0 {
			b.Fatalf("diags=%d toks=%d", len(diags), len(toks))
		}
	}
}

// BenchmarkLexRealFile lexes one real corpus file named by
// FC_BENCH_FILE (skipped when unset). Input bytes are read once
// before the loop, outside the measured region setup.
func BenchmarkLexRealFile(b *testing.B) {
	path := os.Getenv("FC_BENCH_FILE")
	if path == "" {
		b.Skip("FC_BENCH_FILE not set")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	var buf []Token
	for b.Loop() {
		toks, diags := Lex(1, path, src, buf)
		buf = toks
		if len(diags) != 0 || len(toks) == 0 {
			b.Fatalf("diags=%d toks=%d", len(diags), len(toks))
		}
	}
}
