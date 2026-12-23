package compiler

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/incremental"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/snapshot"
	"craftland/compiler/internal/testenv"
)

func BenchmarkCompileHermeticMini(b *testing.B) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		b.Fatal(err)
	}
	tc, err := testenv.NewToolchain(root)
	if err != nil {
		b.Fatal(err)
	}
	editorGen := b.TempDir()
	if err := testenv.WriteEditorGen(editorGen); err != nil {
		b.Fatal(err)
	}
	in, _, err := testenv.Load(root, "mini", editorGen, tc)
	if err != nil {
		b.Fatal(err)
	}
	backend := NewBackendWithRegistry(tc.Registry)
	if _, err := backend.Compile(context.Background(), in, contract.CompileOptions{Workers: 4}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := backend.Compile(context.Background(), in, contract.CompileOptions{Workers: 4}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLoadBuiltinIndexHermeticCold(b *testing.B) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		b.Fatal(err)
	}
	tc, err := testenv.NewToolchain(root)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bs, err := emit.LoadBuiltinSymbol(filepath.Join(tc.Dir, "BuiltinSymbol.json"))
		if err != nil {
			b.Fatal(err)
		}
		if err := loader.LoadCallables(tc.Dir, bs); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkIndexHermeticMiniNoCache(b *testing.B) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		b.Fatal(err)
	}
	assets := filepath.Join(root, "compiler", "testdata", "fixtures", "mini", "Assets")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := buildProjectIndexContext(context.Background(), assets, true, nil, 4); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkIndexHermeticMiniParseCacheWarm(b *testing.B) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		b.Fatal(err)
	}
	assets := filepath.Join(root, "compiler", "testdata", "fixtures", "mini", "Assets")
	cache := incremental.OpenParseCache(b.TempDir())
	scope := "hermetic-test-1.0"
	if _, err := buildProjectIndexCached(context.Background(), assets, true, nil, 4, cache, scope); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := buildProjectIndexCached(context.Background(), assets, true, nil, 4, cache, scope); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSnapshotLoadHermetic(b *testing.B) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		b.Fatal(err)
	}
	tc, err := testenv.NewToolchain(root)
	if err != nil {
		b.Fatal(err)
	}
	editorGen := b.TempDir()
	if err := testenv.WriteEditorGen(editorGen); err != nil {
		b.Fatal(err)
	}
	project := filepath.Join(root, "compiler", "testdata", "fixtures", "mini")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := testenv.LoadProject(project, editorGen, tc); err != nil {
			b.Fatal(err)
		}
	}
}

func fileExistsForBenchmark(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func realToolchainForBenchmark(b *testing.B) (compilerPath, toolchainDir string) {
	compilerPath = os.Getenv("FC_TEST_COMPILER")
	if compilerPath == "" {
		compilerPath = filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Craftland Studio",
			"resources", "LocalData", "Utilities", "UGCLanguage", "release", "fccompile_external_OB56.exe")
		// After crafttool install the slot name carries our fccompiler; the
		// pinned stock binary is the .real.exe backup (same rule as testenv).
		if real := filepath.Join(filepath.Dir(compilerPath), "fccompile_external.real.exe"); fileExistsForBenchmark(real) {
			compilerPath = real
		}
	}
	if _, err := os.Stat(compilerPath); err != nil {
		b.Skip("stock toolchain not available; set FC_TEST_COMPILER")
	}
	return compilerPath, filepath.Dir(compilerPath)
}

func BenchmarkCompilePinnedToolchainMini(b *testing.B) {
	compilerPath, toolchainDir := realToolchainForBenchmark(b)
	project, err := filepath.Abs(filepath.Join("..", "..", "testdata", "fixtures", "mini"))
	if err != nil {
		b.Fatal(err)
	}
	editorGen := b.TempDir()
	symbol := `{"NameSpace":{"Name":"AAAA","UIDSeed":100017},"FileSpaces":[]}` + "\n"
	if err := os.WriteFile(filepath.Join(editorGen, "EditorGenSymbol.json"), []byte(symbol), 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(editorGen, "EditorGenLib.fcc"), nil, 0o644); err != nil {
		b.Fatal(err)
	}
	in, err := snapshot.Load(snapshot.LoadOptions{
		ProjectID: "mini", Kind: contract.InvocationPreview,
		Root: project, AssetsDir: filepath.Join(project, "Assets"),
		EditorGenDir: editorGen, CompilerPath: compilerPath, ToolchainDir: toolchainDir,
	})
	if err != nil {
		b.Fatal(err)
	}
	backend := NewBackend()
	if _, err := backend.Compile(context.Background(), in, contract.CompileOptions{Workers: 4}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := backend.Compile(context.Background(), in, contract.CompileOptions{Workers: 4}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileProject(b *testing.B) {
	project := os.Getenv("FC_TEST_PROJECT")
	if project == "" {
		b.Skip("set FC_TEST_PROJECT to a Studio project")
	}
	compilerPath, toolchainDir := realToolchainForBenchmark(b)
	editorGen := os.Getenv("FC_TEST_EDITORGEN")
	if editorGen == "" {
		editorGen = filepath.Join(project, "Temp", "UGCLanguage", "editorGen")
	}
	in, err := snapshot.Load(snapshot.LoadOptions{
		ProjectID: filepath.Base(filepath.Clean(project)), Kind: contract.InvocationPreview,
		Root: project, AssetsDir: filepath.Join(project, "Assets"),
		EditorGenDir: editorGen, CompilerPath: compilerPath, ToolchainDir: toolchainDir,
	})
	if err != nil {
		b.Fatal(err)
	}
	backend := NewBackend()
	cacheDir := b.TempDir()
	opts := contract.CompileOptions{Workers: 4, CacheDir: cacheDir}
	if _, err := backend.Compile(context.Background(), in, opts); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := backend.Compile(context.Background(), in, opts); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLoadBuiltinIndexPinnedCold(b *testing.B) {
	_, toolchainDir := realToolchainForBenchmark(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bs, err := emit.LoadBuiltinSymbol(filepath.Join(toolchainDir, "BuiltinSymbol.json"))
		if err != nil {
			b.Fatal(err)
		}
		if err := loader.LoadCallables(toolchainDir, bs); err != nil {
			b.Fatal(err)
		}
	}
}
