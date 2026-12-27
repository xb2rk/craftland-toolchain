package cache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"craftland/compiler/contract"
)

// totalManagedBytes sums every byte under L1/L2/L3/logs/legacy layouts that
// maintenance is responsible for.
func totalManagedBytes(t *testing.T, root string) int64 {
	t.Helper()
	var total int64
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil // concurrent maintenance removed it mid-walk
			}
			return err
		}
		if d.IsDir() {
			if d.Name() == "locks" {
				return filepath.SkipDir // persistent advisory lock files, not cache data
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return total
}

func agePath(t *testing.T, path string, age time.Duration) {
	t.Helper()
	at := time.Now().Add(-age)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func policyForTest(maxBytes int64) CachePolicy {
	return CachePolicy{
		MaxBytes:       maxBytes,
		MaxAge:         30 * 24 * time.Hour,
		RecentUseGrace: 0,
		LogMaxBytes:    64,
		LogMaxFiles:    2,
		RemoveLegacy:   true,
	}
}

func TestCacheBoundedAfterNIdentityChanges(t *testing.T) {
	s, root := newStore(t)
	p := policyForTest(0) // measure unbounded size first
	for i := range 8 {
		b := sampleBundle(t, "bounded-"+string(rune('a'+i)))
		if err := s.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	dir, err := s.entryDir(sampleBundle(t, "bounded-a").Identity)
	if err != nil {
		t.Fatal(err)
	}
	agePath(t, dir, 20*time.Minute)
	before := totalManagedBytes(t, root)
	if before <= 1500 {
		t.Fatalf("unexpectedly small baseline: %d", before)
	}
	p.MaxBytes = before / 2
	removed, freed, err := s.Maintain(p)
	if err != nil {
		t.Fatal(err)
	}
	if removed == 0 || freed <= 0 {
		t.Fatalf("maintenance removed nothing: removed=%d freed=%d", removed, freed)
	}
	if after := totalManagedBytes(t, root); after > p.MaxBytes {
		t.Fatalf("cache still over budget: after=%d max=%d", after, p.MaxBytes)
	}
}

func TestAllLayersPrunedIncludingLogs(t *testing.T) {
	s, root := newStore(t)
	b := sampleBundle(t, "all-layers")
	if err := s.Put(b); err != nil {
		t.Fatal(err)
	}
	l2 := filepath.Join(root, "v2", "inc", "_graphs", "ab", "key.bin")
	if err := os.MkdirAll(filepath.Dir(l2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l2, []byte(strings.Repeat("g", 200)), 0o644); err != nil {
		t.Fatal(err)
	}
	agePath(t, l2, time.Hour)
	legacyL1 := filepath.Join(root, "l1", "entry.bin")
	legacyBundles := filepath.Join(root, "bundles", "craftland-emitter", "blob")
	for _, path := range []string{legacyL1, legacyBundles} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("legacy"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"telemetry.jsonl", "shadow.jsonl"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(strings.Repeat("x", 300)), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	p := policyForTest(100)
	if _, _, err := s.Maintain(p); err != nil {
		t.Fatal(err)
	}
	for _, legacy := range []string{filepath.Join(root, "l1"), filepath.Join(root, "bundles")} {
		if _, err := os.Stat(legacy); !os.IsNotExist(err) {
			t.Fatalf("legacy layout survived maintenance: %s (%v)", legacy, err)
		}
	}
	if _, err := os.Stat(l2); !os.IsNotExist(err) {
		t.Fatalf("L2 entry survived maintenance: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(root, "*.jsonl*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) > p.LogMaxFiles {
		t.Fatalf("too many log files after rotation: %v", files)
	}
	if after := totalManagedBytes(t, root); after > p.MaxBytes {
		t.Fatalf("managed bytes over quota: %d > %d", after, p.MaxBytes)
	}
}

func TestPruneSkipsRecentAndLocked(t *testing.T) {
	s, root := newStore(t)
	b := sampleBundle(t, "protect")
	if err := s.Put(b); err != nil {
		t.Fatal(err)
	}
	dir, err := s.entryDir(b.Identity)
	if err != nil {
		t.Fatal(err)
	}
	agePath(t, dir, 30*time.Minute)

	p := policyForTest(1)
	p.RecentUseGrace = time.Hour
	if _, _, err := s.Maintain(p); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := s.Get(b.Identity); err != nil || !hit {
		t.Fatalf("recent entry removed: hit=%v err=%v", hit, err)
	}

	p.RecentUseGrace = 0
	agePath(t, dir, 30*time.Minute)
	lk, busy, err := s.tryLockEntry(dir)
	if err != nil || busy {
		t.Fatalf("tryLockEntry = busy %v err %v", busy, err)
	}
	if _, _, err := s.Maintain(p); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := s.Get(b.Identity); err != nil || !hit {
		t.Fatalf("locked entry removed: hit=%v err=%v", hit, err)
	}
	_ = lk.Release()

	agePath(t, dir, 30*time.Minute)
	if _, _, err := s.Maintain(p); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := s.Get(b.Identity); err != nil || hit {
		t.Fatalf("unprotected entry survived: hit=%v err=%v", hit, err)
	}
	_ = root
}

func TestLogRotation(t *testing.T) {
	s, root := newStore(t)
	p := policyForTest(1 << 20)
	p.LogMaxBytes = 100
	p.LogMaxFiles = 2
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	telemetry := filepath.Join(root, "telemetry.jsonl")
	if err := os.WriteFile(telemetry, []byte(strings.Repeat("t", 500)), 0o644); err != nil {
		t.Fatal(err)
	}
	filesBefore, _ := filepath.Glob(telemetry + "*")
	if len(filesBefore) != 1 {
		t.Fatalf("setup files = %v", filesBefore)
	}
	if _, _, err := s.Maintain(p); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(telemetry + "*")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) > p.LogMaxFiles {
		t.Fatalf("log rotation kept too many files: %v", files)
	}
	if info, err := os.Stat(telemetry); err == nil && info.Size() > p.LogMaxBytes {
		t.Fatalf("active log still oversized: %d", info.Size())
	}
}

func TestHitDoesNotRewriteDirMtime(t *testing.T) {
	s, _ := newStore(t)
	b := sampleBundle(t, "mtime")
	if err := s.Put(b); err != nil {
		t.Fatal(err)
	}
	dir, err := s.entryDir(b.Identity)
	if err != nil {
		t.Fatal(err)
	}
	agePath(t, dir, time.Hour)
	before, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, hit, err := s.Get(b.Identity); err != nil || !hit {
		t.Fatalf("Get = hit %v err %v", hit, err)
	}
	after, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("L3 hit rewrote dir mtime: %v -> %v", before.ModTime(), after.ModTime())
	}
}

func TestPutTriggersBoundedMaintenance(t *testing.T) {
	s, root := newStore(t)
	p := policyForTest(1200)
	p.PruneAsync = true
	s.SetPolicy(p)
	for i := range 8 {
		b := sampleBundle(t, "async-"+string(rune('a'+i)))
		if err := s.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if totalManagedBytes(t, root) <= p.MaxBytes {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("async maintenance did not bound cache: %d > %d", totalManagedBytes(t, root), p.MaxBytes)
}

func TestDefaultPolicyRequiresPositiveBudget(t *testing.T) {
	p := DefaultPolicy()
	if p.MaxBytes <= 0 || p.RecentUseGrace <= 0 || p.LogMaxFiles <= 0 {
		t.Fatalf("invalid default policy: %+v", p)
	}
	var s *Store
	if _, _, err := s.Maintain(CachePolicy{MaxBytes: -1}); err == nil {
		t.Fatal("expected negative budget error")
	}
	_ = contract.GeneratorName
}
