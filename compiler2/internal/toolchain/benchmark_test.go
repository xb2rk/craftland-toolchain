package toolchain

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler2/internal/config"
	"craftland/compiler2/internal/source"
)

func BenchmarkLoadSyntheticToolchain(b *testing.B) {
	f := newFixture(b, defaultFixtureOptions())
	mgr := f.manager(b)
	opts := f.options(mgr)
	if _, err := Load(context.Background(), opts); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Load(context.Background(), opts); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkLoadPinnedToolchainCold measures harvest against the real
// pinned stock toolchain (the v1 baseline for this work was
// ~84ms/op / ~62MB allocs for mirror+callables cold load). Skips
// unless FC_TEST_COMPILER and FC_TEST_PROJECT point at a real
// project with a generated EditorGen.
func BenchmarkLoadPinnedToolchainCold(b *testing.B) {
	compilerPath := os.Getenv("FC_TEST_COMPILER")
	project := os.Getenv("FC_TEST_PROJECT")
	if compilerPath == "" || project == "" {
		b.Skip("set FC_TEST_COMPILER and FC_TEST_PROJECT")
	}
	egenDir := os.Getenv("FC_TEST_EDITORGEN")
	if egenDir == "" {
		egenDir = filepath.Join(project, "Temp", "UGCLanguage", "editorGen")
	}
	if _, err := os.Stat(compilerPath); err != nil {
		b.Skip("stock compiler not available")
	}
	if _, err := os.Stat(filepath.Join(egenDir, "EditorGenSymbol.json")); err != nil {
		b.Skip("project EditorGen not generated")
	}
	mgr, err := source.Load(context.Background(), filepath.Join(project, "Assets"), egenDir)
	if err != nil {
		b.Fatal(err)
	}
	opts := Options{
		Cfg: config.Config{
			ProjectRoot:  project,
			AssetsDir:    filepath.Join(project, "Assets"),
			EditorGenDir: egenDir,
			CompilerPath: compilerPath,
			ToolchainDir: filepath.Dir(compilerPath),
			Workers:      4,
		},
		Sources: mgr,
		Workers: 4,
	}
	if _, err := Load(context.Background(), opts); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Load(context.Background(), opts); err != nil {
			b.Fatal(err)
		}
	}
}
