package emit_test

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/lower"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
)

// BenchmarkEmitPipeline measures the full front-half pipeline
// (parse is excluded: files are parsed once, then
// check+lower+emit run per iteration on fresh registries).
// Baseline recorded at Task 4 landing; regressions >5% against
// this number need a written reason in the commit.
const benchFixtureRoot = "../../testdata/corpus_v1/sema-checker-walker"

func BenchmarkEmitPipeline(b *testing.B) {
	parse := func(paths []string) []*ast.File {
		var files []*ast.File
		for i, p := range paths {
			data, err := os.ReadFile(filepath.Join(benchFixtureRoot, filepath.FromSlash(p)))
			if err != nil {
				b.Fatal(err)
			}
			bag := &contract.Bag{}
			f := parser.ParseFile(source.File{ID: contract.FileID(i + 1), Path: p, Bytes: data}, bag)
			if f != nil && len(p) > 8 && p[:8] == "builtin/" {
				f.Path = filepath.Base(p)
			}
			if f == nil || bag.HasErrors() {
				b.Fatalf("fixture %s parse: %d diags", p, len(bag.Items()))
			}
			files = append(files, f)
		}
		return files
	}
	files := parse([]string{
		"project/Assets/Types.fcc",
		"project/Assets/Other.fcg",
		"project/Assets/Main.fcg",
	})
	builtin := parse([]string{"builtin/Lib.fcc"})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		reg := sema.Build(files, builtin, nil, nil)
		res := sema.CheckProgram(reg, files, sema.PlatformGate{})
		al := alloc.New(dialect.IDFloor, nil)
		reg.AttachAllocator(al)
		reg.AllocateNamedSymbols(al)
		reg.InternDerivedTypes(&res)
		al.FreezeTypes()
		irFiles, _ := lower.LowerProject(files, &res, reg, al, 0)
		reg.AttachMirror(testMirror())
		out := emit.EmitGraphs(irFiles, emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(reg.APIID), GraphID: assembly.GraphIDFunc(nil), DisplayPath: assembly.DisplayPathFunc()}, 0)
		if len(out.Graphs) == 0 {
			b.Fatal("no graphs emitted")
		}
	}
}
