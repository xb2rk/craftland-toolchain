package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTree(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func shaHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestManagerLoadReturnsBytesAndDigests(t *testing.T) {
	assets := t.TempDir()
	egen := t.TempDir()
	writeTree(t, assets, "sub/Graph.fcg", "graph G {}\n")
	writeTree(t, assets, "Lib.fcc", "component C {}\n")
	writeTree(t, assets, "notes.txt", "not a source, must be skipped")
	writeTree(t, egen, "EditorGenSymbol.json", `{"NameSpace":{}}`)
	writeTree(t, egen, "EditorGenLib.fcc", "component E {}\n")

	mgr, err := Load(context.Background(), assets, egen)
	if err != nil {
		t.Fatal(err)
	}
	g, ok := mgr.Get("sub/Graph.fcg")
	if !ok {
		t.Fatal("missing assets file sub/Graph.fcg")
	}
	if string(g.Bytes) != "graph G {}\n" || g.Digest != shaHex("graph G {}\n") || g.Size != int64(len("graph G {}\n")) {
		t.Fatalf("unexpected file record: %+v digest=%s", g, g.Digest)
	}
	if _, ok := mgr.Get("notes.txt"); ok {
		t.Fatal("non-source assets file must not be loaded")
	}
	sym, ok := mgr.GetEditorGen("EditorGenSymbol.json")
	if !ok || sym.Digest != shaHex(`{"NameSpace":{}}`) {
		t.Fatalf("editor file missing or wrong digest: %+v ok=%v", sym, ok)
	}
	files := mgr.AssetsFiles()
	if len(files) != 2 || files[0].Path != "Lib.fcc" || files[1].Path != "sub/Graph.fcg" {
		t.Fatalf("AssetsFiles not sorted/filtered: %+v", files)
	}
	if got := mgr.EditorGenFiles(); len(got) != 2 || got[0].Path != "EditorGenLib.fcc" {
		t.Fatalf("EditorGenFiles unexpected: %+v", got)
	}
}

func TestManagerFingerprintStableAndChangeSensitive(t *testing.T) {
	assets := t.TempDir()
	egen := t.TempDir()
	writeTree(t, assets, "A.fcg", "graph A {}\n")
	writeTree(t, egen, "EditorGenLib.fcc", "component E {}\n")

	mgr, err := Load(context.Background(), assets, egen)
	if err != nil {
		t.Fatal(err)
	}
	fp1 := mgr.StatFingerprint()
	if fp1 == "" {
		t.Fatal("empty fingerprint")
	}
	// Stat-only fingerprint over the same directories must match the loaded one.
	fpStat, err := StatFingerprintDirs(context.Background(), assets, egen)
	if err != nil {
		t.Fatal(err)
	}
	if fpStat != fp1 {
		t.Fatalf("stat fingerprint %q != loaded fingerprint %q", fpStat, fp1)
	}
	// Touching content (size and mtime change) must change the fingerprint.
	writeTree(t, assets, "A.fcg", "graph A {} // edited\n")
	mgr2, err := Load(context.Background(), assets, egen)
	if err != nil {
		t.Fatal(err)
	}
	if mgr2.StatFingerprint() == fp1 {
		t.Fatal("fingerprint did not change after source edit")
	}
	// Mtime-only change (same bytes) must also change it: fingerprint is stat-based.
	p := filepath.Join(assets, "A.fcg")
	future := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(p, future, future); err != nil {
		t.Fatal(err)
	}
	mgr3, err := Load(context.Background(), assets, egen)
	if err != nil {
		t.Fatal(err)
	}
	if mgr3.StatFingerprint() == mgr2.StatFingerprint() {
		t.Fatal("fingerprint did not change after mtime-only change")
	}
}

func TestManagerLoadMissingDirFails(t *testing.T) {
	if _, err := Load(context.Background(), filepath.Join(t.TempDir(), "nope"), t.TempDir()); err == nil {
		t.Fatal("expected error for missing assets dir")
	}
	if _, err := Load(context.Background(), t.TempDir(), filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected error for missing editorGen dir")
	}
}
