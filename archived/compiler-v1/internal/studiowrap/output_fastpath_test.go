package studiowrap

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteBundleAtomicFastPathAndHardlink(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "compiled")
	v1 := map[string][]byte{"a.bin": []byte("alpha"), "b.bin": []byte("bravo")}
	if err := writeBundleAtomic(outDir, v1); err != nil {
		t.Fatal(err)
	}
	// Age the outputs so a rewrite would be visible via mtime.
	old := time.Now().Add(-time.Hour)
	for _, name := range []string{"a.bin", "b.bin"} {
		if err := os.Chtimes(filepath.Join(outDir, name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	// Identical rewrite: no-op fast path must leave files untouched.
	if err := writeBundleAtomic(outDir, v1); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.bin", "b.bin"} {
		info, err := os.Stat(filepath.Join(outDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Before(old.Add(time.Minute)) {
			t.Fatalf("%s was rewritten by identical write (mtime %v)", name, info.ModTime())
		}
	}
	// Extra file in output must be removed when content changes.
	if err := os.WriteFile(filepath.Join(outDir, "extra.txt"), []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(filepath.Join(outDir, "a.bin"))
	if err != nil {
		t.Fatal(err)
	}
	v2 := map[string][]byte{"a.bin": []byte("alpha"), "b.bin": []byte("bravo2")}
	if err := writeBundleAtomic(outDir, v2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "extra.txt")); !os.IsNotExist(err) {
		t.Fatalf("extra file survived changed write, stat err = %v", err)
	}
	after, err := os.Stat(filepath.Join(outDir, "a.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("unchanged a.bin was not reused via hardlink (different file identity)")
	}
	got, err := os.ReadFile(filepath.Join(outDir, "b.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "bravo2" {
		t.Fatalf("b.bin = %q, want bravo2", got)
	}
}
