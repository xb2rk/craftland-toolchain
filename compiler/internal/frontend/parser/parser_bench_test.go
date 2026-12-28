package parser

import (
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/source"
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
		bag := &contract.Bag{}
		_ = ParseFile(file, bag)
		if bag.HasErrors() {
			b.Fatalf("diags: %+v", bag.Items())
		}
	}
}
