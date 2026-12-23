package compiler

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/source"
	"craftland/compiler/internal/testenv"
)

// TestIndexPreparedSourcesUsesManagerBytes proves the single-read
// contract: when the Manager holds different bytes than the disk files
// named by PreparedInputs, indexing must consume the Manager's bytes
// (and therefore report snapshot drift), never silently re-read disk.
func TestIndexPreparedSourcesUsesManagerBytes(t *testing.T) {
	repoRoot := testenv.RepoRoot(t)
	tc, err := testenv.NewToolchain(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	editorGen := t.TempDir()
	if err := testenv.WriteEditorGen(editorGen); err != nil {
		t.Fatal(err)
	}
	root := testenv.FixtureRoot(t, "mini")
	in, _, err := testenv.LoadProject(root, editorGen, tc)
	if err != nil {
		t.Fatal(err)
	}

	// Build a Manager over a mutated copy of the assets tree.
	mutAssets := t.TempDir()
	entries, err := os.ReadDir(filepath.Join(root, "Assets"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, "Assets", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(mutAssets, e.Name()), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	graphPath := filepath.Join(mutAssets, "Main.fcg")
	data, err := os.ReadFile(graphPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(graphPath, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr, err := source.Load(context.Background(), mutAssets, editorGen)
	if err != nil {
		t.Fatal(err)
	}
	_, err = indexPreparedSources(context.Background(), in, nil, 1, nil, mgr)
	if err == nil {
		t.Fatal("expected drift error when Manager bytes differ from PreparedInputs digests")
	}
	if !strings.Contains(err.Error(), "changed while indexing") {
		t.Fatalf("expected drift error from Manager bytes, got: %v", err)
	}

	// Sanity: with the Manager over the real assets, indexing succeeds.
	realMgr, err := source.Load(context.Background(), in.AssetsDir, editorGen)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := indexPreparedSources(context.Background(), in, nil, 1, nil, realMgr)
	if err != nil {
		t.Fatalf("index with real manager failed: %v", err)
	}
	if idx.Files["Main.fcg"] == nil {
		t.Fatal("expected Main.fcg in index")
	}
}
