package studiowrap

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWriteBundleFromCacheHardlinks verifies the L3-hit output fast
// path: files already published in the cache entry are hardlinked into
// the output stage (same inode) instead of copied, and the resulting
// tree matches the bundle exactly.
func TestWriteBundleFromCacheHardlinks(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "cache-files")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"ScriptManifest.json": []byte("{}\n"),
		"AAAA.fccb":           []byte("assembly-bytes"),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(srcDir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outDir := filepath.Join(root, "compiled")
	if err := writeBundleAtomicFromCache(outDir, files, srcDir, true); err != nil {
		t.Fatal(err)
	}
	for name := range files {
		srcInfo, err := os.Stat(filepath.Join(srcDir, name))
		if err != nil {
			t.Fatal(err)
		}
		dstInfo, err := os.Stat(filepath.Join(outDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(srcInfo, dstInfo) {
			t.Fatalf("%s: output is not a hardlink to cache entry", name)
		}
	}

	// With hardlink disabled the bytes are copied (different inode).
	outDir2 := filepath.Join(root, "compiled2")
	if err := writeBundleAtomicFromCache(outDir2, files, srcDir, false); err != nil {
		t.Fatal(err)
	}
	srcInfo, _ := os.Stat(filepath.Join(srcDir, "AAAA.fccb"))
	dstInfo, _ := os.Stat(filepath.Join(outDir2, "AAAA.fccb"))
	if os.SameFile(srcInfo, dstInfo) {
		t.Fatal("AAAA.fccb: expected copy with hardlink disabled, got link")
	}
	data, err := os.ReadFile(filepath.Join(outDir2, "AAAA.fccb"))
	if err != nil || string(data) != "assembly-bytes" {
		t.Fatalf("copied content = %q err %v", data, err)
	}
}
