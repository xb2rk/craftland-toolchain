package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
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

func TestManagerLoadSingleRead(t *testing.T) {
	assets := t.TempDir()
	egen := t.TempDir()
	writeTree(t, assets, "sub/Graph.fcg", "graph G {}\n")
	writeTree(t, assets, "Lib.FCC", "component C {}\n")
	writeTree(t, assets, "notes.txt", "skip me")
	writeTree(t, egen, "EditorGenSymbol.json", `{"NameSpace":{}}`)
	writeTree(t, egen, "EditorGenLib.fcc", "component E {}\n")

	mgr, err := Load(context.Background(), assets, egen)
	if err != nil {
		t.Fatal(err)
	}
	g, ok := mgr.Get("sub/Graph.fcg")
	if !ok || string(g.Bytes) != "graph G {}\n" || g.Digest != shaHex("graph G {}\n") {
		t.Fatalf("graph file wrong: %+v ok=%v", g, ok)
	}
	if _, ok := mgr.Get("notes.txt"); ok {
		t.Fatal("non-source file must be skipped")
	}
	if _, ok := mgr.Get("Lib.FCC"); !ok {
		t.Fatal("extension match must be case-insensitive")
	}
	if sym, ok := mgr.GetEditorGen("EditorGenSymbol.json"); !ok || sym.Digest != shaHex(`{"NameSpace":{}}`) {
		t.Fatalf("editor symbol wrong: %+v ok=%v", sym, ok)
	}
	files := mgr.AssetsFiles()
	if len(files) != 2 || files[0].Path != "Lib.FCC" || files[1].Path != "sub/Graph.fcg" {
		t.Fatalf("AssetsFiles not sorted: %+v", files)
	}
}

func TestManagerFingerprintMatchesStatOnly(t *testing.T) {
	assets := t.TempDir()
	egen := t.TempDir()
	writeTree(t, assets, "A.fcg", "graph A {}\n")
	writeTree(t, egen, "EditorGenLib.fcc", "x")

	mgr, err := Load(context.Background(), assets, egen)
	if err != nil {
		t.Fatal(err)
	}
	fpStat, err := StatFingerprintDirs(context.Background(), assets, egen)
	if err != nil {
		t.Fatal(err)
	}
	if fpStat != mgr.StatFingerprint() {
		t.Fatalf("stat fingerprint mismatch: %q vs %q", fpStat, mgr.StatFingerprint())
	}
	writeTree(t, assets, "A.fcg", "graph A {} // edited longer\n")
	mgr2, err := Load(context.Background(), assets, egen)
	if err != nil {
		t.Fatal(err)
	}
	if mgr2.StatFingerprint() == mgr.StatFingerprint() {
		t.Fatal("fingerprint must change after edit")
	}
}

func TestManagerLoadMissingDir(t *testing.T) {
	if _, err := Load(context.Background(), filepath.Join(t.TempDir(), "nope"), t.TempDir()); err == nil {
		t.Fatal("missing assets dir must fail")
	}
}
