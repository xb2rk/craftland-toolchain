package cache

import (
	"os"
	"path/filepath"
	"testing"
)

// TestEntryFilesDirAndHardlinkCorruption pins the output-hardlink
// contract: after Put, EntryFilesDir points at the published files/
// directory; hardlinking an output file to it and then truncating the
// output (same inode) must be detected by the next Get as corruption,
// never served as a valid bundle.
func TestEntryFilesDirAndHardlinkCorruption(t *testing.T) {
	s, _ := newStore(t)
	bundle := sampleBundle(t, "hardlink1")
	if err := s.Put(bundle); err != nil {
		t.Fatal(err)
	}

	dir, ok := s.EntryFilesDir(bundle.Identity)
	if !ok {
		t.Fatal("EntryFilesDir not found for stored bundle")
	}
	if _, err := os.Stat(filepath.Join(dir, "AAAA.fccb")); err != nil {
		t.Fatalf("entry files dir missing AAAA.fccb: %v", err)
	}
	if _, ok := s.EntryFilesDir(sampleBundle(t, "hardlink-absent").Identity); ok {
		t.Fatal("EntryFilesDir unexpectedly found for absent bundle")
	}

	// Simulate Studio writing output by hardlink then truncating it in
	// place: the cache entry shares the inode and is now corrupt.
	out := filepath.Join(t.TempDir(), "AAAA.fccb")
	if err := os.Link(filepath.Join(dir, "AAAA.fccb"), out); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, []byte("corrupted!!"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := s.Get(bundle.Identity); hit || err == nil {
		t.Fatalf("Get after hardlink truncation = hit %v err %v, want corrupt miss", hit, err)
	}
}
