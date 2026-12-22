package compiler

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/testenv"
)

func fixtureRoot(t *testing.T, name string) string {
	t.Helper()
	return testenv.FixtureRoot(t, name)
}

func testToolchain(t *testing.T) (compilerPath, toolchainDir string) {
	t.Helper()
	return testenv.TestToolchain(t)
}

func realEditorGen(t *testing.T) string {
	t.Helper()
	return testenv.RealEditorGen(t)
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
	return testenv.LoadInputsAt(t, root, editorGen, compilerPath, toolchainDir)
}

func copyDir(src, dst string) error { return testenv.CopyDir(src, dst) }
