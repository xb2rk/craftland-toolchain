// Package filelock provides non-blocking OS advisory file locks shared by
// the wrapper project lock and cache maintenance. Acquire tries exactly
// once and reports ErrBusy under contention instead of waiting, so callers
// own their retry policy and deadline. The kernel releases the lock when
// the holding handle closes — including on process death — so a killed
// holder can never leave stale lock state behind. Lock files are
// persistent by design and must never be deleted: a racing acquirer could
// otherwise lock a different inode than the current holder.
package filelock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ErrBusy reports that the lock is held by another handle or process.
var ErrBusy = errors.New("file lock busy")

// Lock is a held OS advisory lock on a single file handle.
type Lock struct {
	file   *os.File
	once   sync.Once
	relErr error
}

// Acquire opens path (creating parent directories and the file if needed)
// and tries to take an exclusive lock without blocking.
func Acquire(path string) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := tryLock(f); err != nil {
		_ = f.Close()
		if errors.Is(err, ErrBusy) {
			return nil, ErrBusy
		}
		return nil, fmt.Errorf("filelock: %w", err)
	}
	return &Lock{file: f}, nil
}

// File returns the underlying handle for holder-only diagnostic I/O.
// Callers must not unlock or close it directly; use Release.
func (l *Lock) File() *os.File { return l.file }

// Release unlocks and closes the handle. It is idempotent, and the lock
// file itself is deliberately left in place.
func (l *Lock) Release() error {
	if l == nil {
		return nil
	}
	l.once.Do(func() {
		unlock(l.file)
		l.relErr = l.file.Close()
	})
	return l.relErr
}
