package backend

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/testenv"
)

// TestSessionPinsToolchainAgainstDiskDrift is the core Session contract:
// once LoadSession returns, later disk changes to the toolchain must not
// affect Compile — the pinned generation context, editor snapshot and
// builtin index are already in memory. The old LoadInputs+Compile flow
// re-verified (re-read) everything and would fail this test.
func TestSessionPinsToolchainAgainstDiskDrift(t *testing.T) {
	repoRoot := testenv.RepoRoot(t)
	tc, err := testenv.NewToolchain(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	// Copy the hermetic toolchain so this test can corrupt the copy
	// without touching the shared fixture. Registry hashes are derived
	// from identical file contents, so the copy still matches.
	dir := t.TempDir()
	entries, err := os.ReadDir(tc.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(tc.Dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	compilerPath := filepath.Join(dir, "fccompile_test.bin")

	editorGen := t.TempDir()
	if err := testenv.WriteEditorGen(editorGen); err != nil {
		t.Fatal(err)
	}
	root := testenv.FixtureRoot(t, "mini")

	sess, err := LoadSession(context.Background(), LoadOptions{
		ProjectID:    "mini",
		Kind:         contract.InvocationPreview,
		Root:         root,
		AssetsDir:    filepath.Join(root, "Assets"),
		EditorGenDir: editorGen,
		CompilerPath: compilerPath,
		ToolchainDir: dir,
		Registry:     tc.Registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Inputs().DialectID == "" {
		t.Fatal("session inputs missing dialect id")
	}

	// Corrupt every toolchain library file on disk after pinning.
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".fcc" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), []byte("not valid fcg !!!"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	bundle, err := sess.Compile(context.Background(), contract.CompileOptions{Workers: 2})
	if err != nil {
		t.Fatalf("compile after toolchain drift must use pinned inputs: %v", err)
	}
	if !bundle.Validation.Valid {
		t.Fatalf("pinned compile produced invalid bundle: %+v", bundle.Validation)
	}
	if len(bundle.Files) == 0 {
		t.Fatal("pinned compile produced no files")
	}

	// And the identity must match the plain LoadInputs path for the
	// same (now corrupted) disk state? No — LoadInputs hashes current
	// disk and would reject the drifted toolchain; that contrast is
	// exactly why Session exists. Here we only pin that a fresh
	// LoadInputs against the corrupted copy fails closed.
	if _, err := LoadInputs(context.Background(), LoadOptions{
		ProjectID:    "mini",
		Root:         root,
		AssetsDir:    filepath.Join(root, "Assets"),
		EditorGenDir: editorGen,
		CompilerPath: compilerPath,
		ToolchainDir: dir,
		Registry:     tc.Registry,
	}); err == nil {
		t.Fatal("LoadInputs against drifted toolchain unexpectedly succeeded")
	}
}
