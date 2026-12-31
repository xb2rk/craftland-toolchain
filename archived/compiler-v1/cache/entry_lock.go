package cache

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"craftland/compiler/internal/filelock"
)

// entryLockPath maps an entry dir to its persistent striped lock file. The
// bounded stripe set is never pruned: deleting a lock file could let
// another process lock a different inode than a racing acquirer.
func (s *Store) entryLockPath(dir string) string {
	sum := sha256.Sum256([]byte(filepath.Base(dir)))
	return filepath.Join(s.root, "locks", "l3", fmt.Sprintf("%02x.lock", sum[0]))
}

// tryLockEntry attempts the entry stripe lock exactly once. busy=true means
// another handle holds it; maintenance callers skip the entry rather than
// block behind a live writer.
func (s *Store) tryLockEntry(dir string) (lk *filelock.Lock, busy bool, err error) {
	locks := filepath.Dir(s.entryLockPath(dir))
	if err := os.MkdirAll(locks, 0o755); err != nil {
		return nil, false, err
	}
	lk, err = filelock.Acquire(s.entryLockPath(dir))
	if errors.Is(err, filelock.ErrBusy) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("cache: lock entry %s: %w", filepath.Base(dir), err)
	}
	return lk, false, nil
}
