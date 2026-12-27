package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"craftland/compiler/internal/filelock"
)

// Get and Put on existing entries must never block behind the maintenance
// stripe lock: published entries are immutable, so reads need no lock and
// a busy stripe is reported to maintenance only.
func TestEntryAccessDoesNotBlockOnStripeLock(t *testing.T) {
	s, _ := newStore(t)
	b := sampleBundle(t, "lockfree")
	if err := s.Put(b); err != nil {
		t.Fatal(err)
	}
	dir := mustEntryDir(t, s, b.Identity)
	lk, err := filelock.Acquire(s.entryLockPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		if _, hit, err := s.Get(b.Identity); err != nil || !hit {
			done <- err
			return
		}
		done <- s.Put(b)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("access under held stripe lock: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Get/Put blocked behind maintenance lock")
	}
	_ = lk.Release()
}

func TestCleanSkipsLockedEntry(t *testing.T) {
	s, _ := newStore(t)
	b := sampleBundle(t, "clean-skip")
	if err := s.Put(b); err != nil {
		t.Fatal(err)
	}
	dir := mustEntryDir(t, s, b.Identity)
	lk, err := filelock.Acquire(s.entryLockPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	removed, _, err := s.Clean()
	if err != nil {
		t.Fatalf("Clean with locked entry: %v", err)
	}
	if removed != 0 {
		t.Fatalf("Clean removed %d locked entries, want 0", removed)
	}
	if _, hit, err := s.Get(b.Identity); err != nil || !hit {
		t.Fatalf("locked entry lost: hit=%v err=%v", hit, err)
	}
	_ = lk.Release()
	removed, _, err = s.Clean()
	if err != nil || removed != 1 {
		t.Fatalf("Clean after release = %d, %v, want 1/nil", removed, err)
	}
}

func TestCleanSweepsOrphanStaging(t *testing.T) {
	s, root := newStore(t)
	oldStage := filepath.Join(root, "v2", "l3", "ab", ".stage-old123")
	recentStage := filepath.Join(root, "v2", "l3", "ab", ".stage-new456")
	oldTmp := filepath.Join(root, "v2", "inc", "cd", ".cache-old.tmp")
	recentTmp := filepath.Join(root, "v2", "inc", "cd", ".parse-new.tmp")
	for _, p := range []string{oldStage, recentStage} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "entry.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{oldTmp, recentTmp} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * time.Hour)
	for _, p := range []string{oldStage, oldTmp} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	removed, _, err := s.Clean()
	if err != nil {
		t.Fatal(err)
	}
	if removed != 0 {
		t.Fatalf("Clean removed %d entries, want 0 (sweep is not entry removal)", removed)
	}
	for _, p := range []string{oldStage, oldTmp} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("orphan %s survived sweep: %v", p, err)
		}
	}
	for _, p := range []string{recentStage, recentTmp} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("recent staging %s swept: %v", p, err)
		}
	}
}
