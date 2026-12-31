package session_test

import (
	"fmt"
	"testing"

	"craftland/compiler/internal/session"
	"craftland/compiler/internal/source"
)

// BenchmarkCompile is the Phase 8R Inc10 end-to-end gate:
// a hermetic multi-graph project (fake generation + 96
// in-memory graph files) through the whole session pipeline
// (parse → check → freeze → lower → emit → assembly →
// validate → materialize). It replaces the census-duration
// proxy for the >5% regression gate; the 6-project real
// compile stays an env-gated correctness check, never a
// benchmark. Setup (generation + file synthesis) stays
// outside the timer.
func BenchmarkCompile(b *testing.B) {
	gen := fakeGeneration()
	files := projectFiles()
	for i := 0; i < 96; i++ {
		src := fmt.Sprintf(`import "Lib.fcc" as Lib
import "./Types.fcc" as Types

static graph Gen%02d {
  Count int = %d
  Label string = "gen-%d"

  func Bump%02d() int {
    Count += 1
    return Count
  }

  func Reset%02d() {
    Count = 0
  }
}
`, i, i, i, i, i)
		files = append(files, source.File{
			Path:  fmt.Sprintf("Assets/Gen%02d.fcg", i),
			Bytes: []byte(src),
		})
	}
	req := session.Request{
		Generation: gen,
		Files:      files,
		Mode:       session.ModeFull,
		Manifest:   true,
	}
	if res := session.Compile(req); res.Diags.HasErrors() {
		b.Fatalf("bench setup compile failed: %v", res.Diags.Items())
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := session.Compile(req)
		if res.Diags.HasErrors() {
			b.Fatalf("compile failed: %v", res.Diags.Items())
		}
	}
}
