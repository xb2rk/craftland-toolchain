package testenv

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/config"
	"craftland/compiler2/internal/parser"
	"craftland/compiler2/internal/source"
	"craftland/compiler2/internal/toolchain"
)

// StockCompiler resolves the installed stock compiler executable for
// parity tests: FC_TEST_COMPILER override, else the Studio OB56
// install (preferring the .real.exe backup left by slot installs).
// It skips the test when no stock binary is available, unless
// FC_REQUIRE_STOCK_PARITY=1 makes absence a hard failure.
func StockCompiler(t *testing.T) string {
	t.Helper()
	if env := os.Getenv("FC_TEST_COMPILER"); env != "" {
		if _, err := os.Stat(env); err != nil {
			t.Fatalf("FC_TEST_COMPILER=%q: %v", env, err)
		}
		return env
	}
	releaseDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Craftland Studio",
		"resources", "LocalData", "Utilities", "UGCLanguage", "release")
	candidate := filepath.Join(releaseDir, "fccompile_external_OB56.exe")
	if real := filepath.Join(releaseDir, "fccompile_external.real.exe"); fileExists(real) {
		candidate = real
	}
	if _, err := os.Stat(candidate); err != nil {
		if os.Getenv("FC_REQUIRE_STOCK_PARITY") == "1" {
			t.Fatalf("stock toolchain unavailable: set FC_TEST_COMPILER: %v", err)
		}
		t.Skip("stock toolchain not available; set FC_TEST_COMPILER")
	}
	return candidate
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// RealEditorGen resolves a real EditorGen snapshot: FC_TEST_EDITORGEN
// override, else the local PlantsVsZombiesFCC project. Skips when
// unavailable (parity tests need a generated snapshot to compile
// against, exactly like stock does).
func RealEditorGen(t *testing.T) string {
	t.Helper()
	if env := os.Getenv("FC_TEST_EDITORGEN"); env != "" {
		if _, err := os.Stat(filepath.Join(env, "EditorGenSymbol.json")); err != nil {
			t.Fatalf("FC_TEST_EDITORGEN=%q: %v", env, err)
		}
		return env
	}
	candidate := filepath.Join(os.Getenv("USERPROFILE"), "Documents", "Craftland Studio", "Projects",
		"PlantsVsZombiesFCC", "Temp", "UGCLanguage", "editorGen")
	if _, err := os.Stat(filepath.Join(candidate, "EditorGenSymbol.json")); err != nil {
		t.Skip("real EditorGen snapshot not available; set FC_TEST_EDITORGEN")
	}
	return candidate
}

// StageWorkspace copies a fixture's Assets tree plus an EditorGen
// snapshot into a fresh temp workspace and returns it. Stock runs
// mutate their output tree, so every parity run stages its own copy.
func StageWorkspace(t *testing.T, fixtureRoot, editorGen string) string {
	t.Helper()
	work := t.TempDir()
	if err := copyTree(filepath.Join(fixtureRoot, "Assets"), filepath.Join(work, "Assets")); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(editorGen, filepath.Join(work, "EditorGen")); err != nil {
		t.Fatal(err)
	}
	return work
}

func copyTree(src, dst string) error {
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
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// RunStock executes the stock compiler over a staged workspace and
// returns its output directory. A stock rejection fails the test
// with the compiler output attached.
func RunStock(t *testing.T, work, compilerPath string) string {
	t.Helper()
	args := []string{
		"-i", "Assets", "-o", "compiled",
		"-e", "EditorGen", "-s", filepath.Join("EditorGen", "EditorGenSymbol.json"),
		"-g", "-bnd", "-----------boundary-----------",
	}
	cmd := exec.Command(compilerPath, args...)
	cmd.Dir = work
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("stock compiler rejected workspace: %v\n%s", err, out)
	}
	return filepath.Join(work, "compiled")
}

// LoadProject loads a staged workspace the compiler2 way — sources
// through source.Manager (single read), Generation through
// toolchain.Load, project files parsed from Manager bytes — and
// returns the generation plus parsed project ASTs ready for bind.
func LoadProject(t *testing.T, work, compilerPath string) (*toolchain.Generation, []*ast.File) {
	t.Helper()
	ctx := context.Background()
	assetsDir := filepath.Join(work, "Assets")
	egenDir := filepath.Join(work, "EditorGen")
	mgr, err := source.Load(ctx, assetsDir, egenDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		ProjectRoot:  work,
		AssetsDir:    assetsDir,
		EditorGenDir: egenDir,
		CompilerPath: compilerPath,
		ToolchainDir: filepath.Dir(compilerPath),
		Workers:      4,
	}
	gen, err := toolchain.Load(ctx, toolchain.Options{Cfg: cfg, Sources: mgr, Workers: 4})
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, f := range mgr.AssetsFiles() {
		parsed, diags := parser.Parse(f.Path, string(f.Bytes))
		if len(diags) != 0 {
			t.Fatalf("parse %s: %v", f.Path, diags[:1])
		}
		files = append(files, parsed)
	}
	return gen, files
}
