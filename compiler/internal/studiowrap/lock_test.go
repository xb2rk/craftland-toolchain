package studiowrap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProjectLockMutualExclusionAndRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks", "project.lock")
	first, err := acquireProjectLock(context.Background(), path, time.Second, time.Minute, 5*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	acquired := make(chan struct{})
	var second *projectLock
	var secondErr error
	go func() {
		second, secondErr = acquireProjectLock(context.Background(), path, time.Second, time.Minute, 5*time.Millisecond)
		close(acquired)
	}()
	select {
	case <-acquired:
		t.Fatal("second lock acquired while first held")
	case <-time.After(50 * time.Millisecond):
	}
	first.Release()
	first.Release() // idempotent
	select {
	case <-acquired:
		if secondErr != nil {
			t.Fatalf("second acquire: %v", secondErr)
		}
		second.Release()
	case <-time.After(2 * time.Second):
		t.Fatal("second lock did not acquire after release")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("lock file remains after release: %v", err)
	}
}

func TestProjectLockTimeoutAndCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project.lock")
	held, err := acquireProjectLock(context.Background(), path, time.Second, time.Minute, 5*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	_, err = acquireProjectLock(context.Background(), path, 30*time.Millisecond, time.Minute, 5*time.Millisecond)
	if err == nil {
		t.Fatal("contended lock did not time out")
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(15 * time.Millisecond)
		cancel()
	}()
	_, err = acquireProjectLock(ctx, path, time.Second, time.Minute, 5*time.Millisecond)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled acquire error = %v, want context.Canceled", err)
	}
}

func TestProjectLockStaleReclaimAndHeartbeat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project.lock")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("token=stale\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	lk, err := acquireProjectLock(context.Background(), path, time.Second, 100*time.Millisecond, 5*time.Millisecond)
	if err != nil {
		t.Fatalf("reclaim stale lock: %v", err)
	}
	defer lk.Release()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) == "token=stale\n" {
		t.Fatal("stale lock was not replaced")
	}

	// A live holder is kept fresh by the heartbeat and must not be stolen
	// even after staleAfter has elapsed.
	time.Sleep(250 * time.Millisecond)
	shortCtx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	other, err := acquireProjectLock(shortCtx, path, time.Second, 80*time.Millisecond, 5*time.Millisecond)
	if err == nil {
		other.Release()
		t.Fatal("live lock was stolen despite heartbeat")
	}
}

func TestProjectLockReleaseKeepsReclaimedLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project.lock")
	lk, err := acquireProjectLock(context.Background(), path, time.Second, time.Minute, 5*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("token=someone-else\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lk.Release()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("release removed a lock it no longer owned: %v", err)
	}
}

func TestLockNameForPathNormalizesCaseAndSeparators(t *testing.T) {
	a := lockNameForPath(`C:\Projects\Demo\Assets\..`)
	b := lockNameForPath(`c:/projects/demo`)
	if a != b {
		t.Fatalf("lock names differ: %q vs %q", a, b)
	}
	if len(a) != 16+len(".lock") {
		t.Fatalf("unexpected lock name length: %q", a)
	}
}
