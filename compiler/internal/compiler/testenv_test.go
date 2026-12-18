package compiler

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/snapshot"
)

func fixtureRoot(t *testing.T, name string) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatal(err)
	}
	return root
}

func testToolchain(t *testing.T) (compilerPath, toolchainDir string) {
	t.Helper()
	if env := os.Getenv("FC_TEST_COMPILER"); env != "" {
		if _, err := os.Stat(env); err != nil {
			t.Fatalf("FC_TEST_COMPILER=%q: %v", env, err)
		}
		return env, filepath.Dir(env)
	}
	candidate := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Craftland Studio",
		"resources", "LocalData", "Utilities", "UGCLanguage", "release", "fccompile_external_OB56.exe")
	if _, err := os.Stat(candidate); err != nil {
		if os.Getenv("FC_REQUIRE_STOCK_PARITY") == "1" {
			t.Fatalf("stock toolchain unavailable: set FC_TEST_COMPILER or pass crafttool parity --compiler: %v", err)
		}
		t.Skip("stock toolchain not available; set FC_TEST_COMPILER")
	}
	return candidate, filepath.Dir(candidate)
}

func realEditorGen(t *testing.T) string {
	t.Helper()
	if env := os.Getenv("FC_TEST_EDITORGEN"); env != "" {
		if _, err := os.Stat(filepath.Join(env, "EditorGenSymbol.json")); err != nil {
			t.Fatalf("FC_TEST_EDITORGEN=%q: %v", env, err)
		}
		return env
	}
	candidates := []string{
		filepath.Join(os.Getenv("USERPROFILE"), "Documents", "Craftland Studio", "Projects",
			"PlantsVsZombiesFCC", "Temp", "UGCLanguage", "editorGen"),
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(filepath.Join(candidate, "EditorGenSymbol.json")); err == nil {
			return candidate
		}
	}
	t.Skip("real EditorGen snapshot not available; set FC_TEST_EDITORGEN")
	return ""
}

// syntheticEditorGen builds a minimal deterministic EditorGen snapshot.
// The emitter only needs a pinned namespace/seed and a parseable library;
// the stock compiler itself is not run against this fixture.
func syntheticEditorGen(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	symbol := `{"NameSpace":{"Name":"AAAA","UIDSeed":100017},"FileSpaces":[]}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "EditorGenSymbol.json"), []byte(symbol), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "EditorGenLib.fcc"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func loadTestInputs(t *testing.T, fixture, editorGen string) contract.PreparedInputs {
	t.Helper()
	compilerPath, toolchainDir := testToolchain(t)
	root := fixtureRoot(t, fixture)
	return loadInputsAt(t, root, editorGen, compilerPath, toolchainDir)
}

func loadInputsAt(t *testing.T, root, editorGen, compilerPath, toolchainDir string) contract.PreparedInputs {
	t.Helper()
	in, err := snapshot.Load(snapshot.LoadOptions{
		ProjectID:    filepath.Base(root),
		Kind:         contract.InvocationPreview,
		Root:         root,
		AssetsDir:    filepath.Join(root, "Assets"),
		EditorGenDir: editorGen,
		CompilerPath: compilerPath,
		ToolchainDir: toolchainDir,
	})
	if err != nil {
		t.Fatalf("snapshot.Load: %v", err)
	}
	return in
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}
