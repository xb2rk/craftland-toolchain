package alloc

import (
	"fmt"
	"testing"

	"craftland/compiler/internal/dialect"
)

func BenchmarkStableID(b *testing.B) {
	keys := make([]string, 0, 1024)
	for i := 0; i < 1024; i++ {
		keys = append(keys, fmt.Sprintf("Component%d.Member%d", i%32, i))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		a := New(uint64(dialect.IDFloor), nil)
		for _, k := range keys {
			if id := a.StableID("prop", k); id == 0 {
				b.Fatal("StableID returned 0")
			}
		}
	}
}
