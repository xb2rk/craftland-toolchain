package blobstore

import (
	"os"
	"testing"
	"time"
)

// TestMaintainSkipsLockedEntry pins the try-lock contract: an
// entry whose publish lock is held survives Maintain even past
// age expiry, and is removed once the lock is released.
func TestMaintainSkipsLockedEntry(t *testing.T) {
	p := DefaultPolicy(t.TempDir())
	p.MaxAge = time.Hour
	p.RecentUseGrace = 0
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	key := DiskCacheKey("test-v1", "locked")
	if err := s.Put(key, []byte("locked payload")); err != nil {
		t.Fatal(err)
	}
	path, err := s.blobPath(key)
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	release, ok := tryLockFile(s.lockPath(key))
	if !ok {
		t.Fatal("test could not take the publish lock")
	}
	if err := s.Maintain(); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(path); statErr != nil {
		t.Fatalf("locked entry must survive Maintain, stat err = %v", statErr)
	}
	release()
	if err := s.Maintain(); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("unlocked expired entry must be removed, stat err = %v", statErr)
	}
}
