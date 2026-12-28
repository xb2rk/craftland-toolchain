package emit_test

import (
	"fmt"
	"strings"
	"testing"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/emit"
	"craftland/compiler-v3/internal/lower"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/testkit"
	"craftland/compiler-v3/internal/toolchain"
)

// BenchmarkEmitGraph is the regression bench for the emit layer
// (full sema+lower+emit pipeline on a multi-func graph).
func BenchmarkEmitGraph(b *testing.B) {
	m, err := toolchain.ParseMirror([]byte(testkit.MirrorJSON))
	if err != nil {
		b.Fatal(err)
	}
	libFiles := []source.File{
		{ID: 1, Path: "libs/Game.fcc", Digest: contract.SumSHA256([]byte(emitLib)), Bytes: []byte(emitLib)},
		{ID: 2, Path: "libs/StdLibrary.fcc", Digest: contract.SumSHA256([]byte(testkit.StdLibSource)), Bytes: []byte(testkit.StdLibSource)},
	}
	gen := toolchain.NewGenerationFromInputs("bench", dialect.OB56Descriptor(), m, libFiles)
	var sb strings.Builder
	sb.WriteString("graph Main {\n  n int = 1\n  func Inc(x int) int {\n    return x + 1\n  }\n")
	for i := 0; i < 16; i++ {
		fmt.Fprintf(&sb, "  func F%d(x int) int {\n    var y int = x + n\n    if y > 0 {\n      return Inc(y)\n    }\n    return y\n  }\n", i)
	}
	sb.WriteString("}\n")
	src := sb.String()
	files := []source.File{{ID: 1, Path: "main.fcg", Digest: contract.SumSHA256([]byte(src)), Bytes: []byte(src)}}
	res := sema.CheckWithResult(gen, files)
	lowered, ldiags := lower.LowerProject(res)
	if len(ldiags) != 0 {
		b.Fatalf("lower diags: %+v", ldiags)
	}
	alloc := sema.Allocate(res.Index, gen)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		out := emit.EmitProject(lowered, res.Index, gen, alloc)
		if len(out.Diagnostics) != 0 {
			b.Fatalf("emit diags: %+v", out.Diagnostics)
		}
		if len(out.Graphs) != 1 {
			b.Fatalf("graphs=%d", len(out.Graphs))
		}
	}
}
