package driver

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/cache"
	"craftland/compiler-v2/internal/model"
)

func fixtureB(b *testing.B, name string) []byte {
	b.Helper()
	s, err := os.ReadFile(filepath.Join("..", "..", "testdata", "synthetic", name))
	if err != nil {
		b.Fatal(err)
	}
	return s
}

func BenchmarkSessionEndToEnd(b *testing.B) {
	src := fixtureB(b, "mini_graph.fcg")
	for i := 0; i < b.N; i++ {
		s := New(Options{Workers: 1, Schema: model.SyntheticOB56Registry{}})
		s.AddSource("mini_graph.fcg", src)
		res := s.Run()
		if res.Diagnostics.HasError() {
			b.Fatalf("diags: %v", res.Diagnostics)
		}
	}
}

func BenchmarkSessionEndToEndParallel4(b *testing.B) {
	src := fixtureB(b, "mini_graph.fcg")
	for i := 0; i < b.N; i++ {
		s := New(Options{Workers: 4, Schema: model.SyntheticOB56Registry{}})
		s.AddSource("mini_graph.fcg", src)
		res := s.Run()
		if res.Diagnostics.HasError() {
			b.Fatalf("diags: %v", res.Diagnostics)
		}
	}
}

func BenchmarkSessionCacheHit(b *testing.B) {
	src := fixtureB(b, "mini_graph.fcg")
	mem := cache.NewMemory()
	// warm
	s := New(Options{Workers: 1, Schema: model.SyntheticOB56Registry{}, Cache: mem})
	s.AddSource("mini_graph.fcg", src)
	if res := s.Run(); res.Diagnostics.HasError() {
		b.Fatalf("warm: %v", res.Diagnostics)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s := New(Options{Workers: 1, Schema: model.SyntheticOB56Registry{}, Cache: mem})
		s.AddSource("mini_graph.fcg", src)
		res := s.Run()
		if res.Diagnostics.HasError() {
			b.Fatalf("diags: %v", res.Diagnostics)
		}
	}
}
