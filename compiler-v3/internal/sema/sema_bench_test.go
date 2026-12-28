package sema

import (
	"fmt"
	"strings"
	"testing"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/testkit"
	"craftland/compiler-v3/internal/toolchain"
)

// benchGen builds the same hermetic generation as testGen without a
// *testing.T (benchmarks have none).
func benchGen(b *testing.B, libSrc string) *toolchain.Generation {
	b.Helper()
	m, err := toolchain.ParseMirror([]byte(testkit.MirrorJSON))
	if err != nil {
		b.Fatal(err)
	}
	libFiles := []source.File{
		{ID: 1, Path: "libs/Game.fcc", Digest: contract.SumSHA256([]byte(libSrc)), Bytes: []byte(libSrc)},
		{ID: 2, Path: "libs/StdLibrary.fcc", Digest: contract.SumSHA256([]byte("func NativePrint(s string)\n")), Bytes: []byte("func NativePrint(s string)\n")},
	}
	return toolchain.NewGenerationFromInputs("bench", nil, m, libFiles)
}

func benchProject(files int) []source.File {
	var out []source.File
	for i := 0; i < files; i++ {
		var sb strings.Builder
		sb.WriteString("import \"Game.fcc\" as Game\n")
		fmt.Fprintf(&sb, "graph G%d {\n", i)
		sb.WriteString("  n int = 1\n")
		sb.WriteString("  func F(x int) int {\n    var y int = x + n + Game.E.A\n    return Game.TakesInt(y)\n  }\n}\n")
		out = append(out, srcFile(i+1, fmt.Sprintf("g%d.fcg", i), sb.String()))
	}
	return out
}

// BenchmarkCheckMiniLib is the regression bench for the checklist
// quadratic: registry build + full check over a small multi-file
// project. A reintroduced per-resolve symbol scan shows up here as
// super-linear growth with file count.
func BenchmarkCheckMini(b *testing.B) {
	gen := benchGen(b, checkLib)
	project := benchProject(8)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		res := CheckWithResult(gen, project)
		if len(res.Diagnostics) != 0 {
			b.Fatalf("diags: %+v", res.Diagnostics)
		}
		if len(res.Refs) == 0 {
			b.Fatal("expected refs recorded")
		}
	}
}

func BenchmarkBuildIndex(b *testing.B) {
	gen := benchGen(b, checkLib)
	project := benchProject(8)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		ix, diags := Build(gen, project)
		if len(diags) != 0 {
			b.Fatalf("diags: %+v", diags)
		}
		if len(ix.Symbols()) == 0 {
			b.Fatal("expected symbols")
		}
	}
}
