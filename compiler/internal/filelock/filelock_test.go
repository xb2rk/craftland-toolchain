package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAcquireMutualExclusionAndRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks", "project.lock")
	first, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(path); !errors.Is(err, ErrBusy) {
		t.Fatalf("second acquire err = %v, want ErrBusy", err)
	}
	first.Release()
	first.Release() // idempotent
	second, err := Acquire(path)
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	defer second.Release()
	// The lock file itself is persistent by design: deleting it would let
	// another process lock a different inode than a racing acquirer.
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("lock file removed on release: %v", err)
	}
}

func TestCloseWithoutReleaseFreesLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project.lock")
	first, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a killed holder: the OS reclaims the byte-range lock as soon
	// as the handle closes, with no unlock or cleanup at all.
	if err := first.file.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := Acquire(path)
	if err != nil {
		t.Fatalf("acquire after holder death: %v", err)
	}
	defer second.Release()
}
