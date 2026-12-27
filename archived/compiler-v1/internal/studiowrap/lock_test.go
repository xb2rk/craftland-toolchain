package studiowrap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestProjectLockMutualExclusionAndRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks", "project.lock")
	first, err := acquireProjectLock(context.Background(), path, time.Second, 5*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireProjectLock(context.Background(), path, 30*time.Millisecond, 5*time.Millisecond); err == nil {
		t.Fatal("second lock acquired while first held")
	}
	first.Release()
	first.Release() // idempotent
	second, err := acquireProjectLock(context.Background(), path, time.Second, 5*time.Millisecond)
	if err != nil {
		t.Fatalf("second acquire after release: %v", err)
	}
	second.Release()
	// The lock file is persistent by design (deleting it would split the
	// lock across inodes); release only frees the OS byte-range lock.
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("lock file removed on release: %v", err)
	}
}

func TestProjectLockTimeoutAndCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project.lock")
	held, err := acquireProjectLock(context.Background(), path, time.Second, 5*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	if _, err := acquireProjectLock(context.Background(), path, 30*time.Millisecond, 5*time.Millisecond); err == nil {
		t.Fatal("contended lock did not time out")
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(15 * time.Millisecond)
		cancel()
	}()
	if _, err := acquireProjectLock(ctx, path, time.Second, 5*time.Millisecond); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled acquire error = %v, want context.Canceled", err)
	}
}

func TestProjectLockLeftoverFromDeadHolderIsFree(t *testing.T) {
	// A previous holder killed mid-compile leaves the lock file behind with
	// a dead pid and a fresh mtime. The old heartbeat scheme made the next
	// run wait out the stale window; with an OS advisory lock nobody holds
	// the byte range, so acquisition succeeds immediately.
	path := filepath.Join(t.TempDir(), "locks", "project.lock")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	dead := "pid=4194303\nstarted=2026-01-01T00:00:00Z\n"
	if err := os.WriteFile(path, []byte(dead), 0o644); err != nil {
		t.Fatal(err)
	}
	lk, err := acquireProjectLock(context.Background(), path, 200*time.Millisecond, 5*time.Millisecond)
	if err != nil {
		t.Fatalf("acquire over dead holder's leftover lock: %v", err)
	}
	defer lk.Release()
}

func TestProjectLockTimeoutNamesHolderPID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project.lock")
	held, err := acquireProjectLock(context.Background(), path, time.Second, 5*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	_, err = acquireProjectLock(context.Background(), path, 40*time.Millisecond, 5*time.Millisecond)
	if err == nil {
		t.Fatal("contended lock did not time out")
	}
	want := "pid " + strconv.Itoa(os.Getpid())
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("timeout error %q does not name holder %s", err, want)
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
