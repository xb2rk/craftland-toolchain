package parser

import (
	"testing"

	"craftland/compiler-v2.5/internal/source"
)

func BenchmarkParseFile(b *testing.B) {
	src := []byte(`import "List.fcc" as List
graph Main {
  val int = 1
  func F(xs List<int>) int {
    var total int = 0
    for i = 0, 10, 1 {
      total += i
    }
    if total > 0 {
      return total
    }
    return 0
  }
}`)
	file := source.File{ID: 1, Path: "bench.fcg", Bytes: src}
	b.ReportAllocs()
	for b.Loop() {
		res := ParseFile(file)
		if len(res.Diagnostics) != 0 {
			b.Fatalf("diags: %+v", res.Diagnostics)
		}
	}
}
