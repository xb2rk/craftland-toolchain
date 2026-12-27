package toolchain

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/config"
	"craftland/compiler-v2/source"
)

func realToolchainDir() string {
	return filepath.Join(os.Getenv("USERPROFILE"), ".vscode", "extensions",
		"craftlandstudio.ffugclanguage-1.12.0", "library", "release")
}

func realEditorGenDir() string {
	return filepath.Join(os.Getenv("USERPROFILE"), "Documents", "Craftland Studio",
		"Projects", "PlantsVsZombiesFCC", "Temp", "UGCLanguage", "editorGen")
}

func realConfig(tb testing.TB) config.Config {
	tb.Helper()
	dir := realToolchainDir()
	if _, err := os.Stat(dir); err != nil {
		tb.Skipf("pinned toolchain unavailable: %v", err)
	}
	cfg := config.Config{
		ToolchainDir: dir,
		CompilerPath: filepath.Join(dir, "fccompile.exe"),
		CacheRoot:    tb.TempDir(),
		Workers:      4,
	}
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		tb.Fatal(err)
	}
	return cfg
}

func TestLoadRealPinnedToolchain(t *testing.T) {
	cfg := realConfig(t)
	editor := realEditorGenDir()
	opts := source.Options{Workers: 4}
	if _, err := os.Stat(editor); err == nil {
		opts.EditorGenDir = editor
	}
	mgr, err := source.Load(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	gen, err := Load(context.Background(), cfg, mgr)
	if err != nil {
		t.Fatal(err)
	}
	if len(gen.Libraries) != 48 || gen.SemanticDigest == ([32]byte{}) {
		t.Fatalf("unexpected generation: libs=%d digest=%v", len(gen.Libraries), gen.SemanticDigest)
	}
}

func BenchmarkLoadPinnedToolchainCold(b *testing.B) {
	cfg := realConfig(b)
	editor := realEditorGenDir()
	opts := source.Options{Workers: 4}
	if _, err := os.Stat(editor); err == nil {
		opts.EditorGenDir = editor
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		mgr, err := source.Load(context.Background(), opts)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := Load(context.Background(), cfg, mgr); err != nil {
			b.Fatal(err)
		}
	}
}
