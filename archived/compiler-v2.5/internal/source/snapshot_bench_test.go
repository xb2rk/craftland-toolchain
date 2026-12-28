package source

import (
	"fmt"
	"testing"
	"testing/fstest"
)

func BenchmarkReadSnapshot(b *testing.B) {
	fsys := fstest.MapFS{}
	paths := make([]string, 0, 256)
	for i := 0; i < 256; i++ {
		name := fmt.Sprintf("file_%03d.fcg", i)
		fsys[name] = &fstest.MapFile{Data: []byte("graph G { func F() { return 1; } } // payload")}
		paths = append(paths, name)
	}
	b.ReportAllocs()
	for b.Loop() {
		s, err := ReadSnapshot(fsys, paths)
		if err != nil {
			b.Fatal(err)
		}
		if s.Len() != 256 {
			b.Fatalf("len=%d", s.Len())
		}
	}
}
