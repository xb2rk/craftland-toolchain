package cache

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
)

// Use persistent striped lock files so all Store handles and processes that
// share a root coordinate on the same files. The bounded set is never pruned:
// deleting a lock file could let another process lock a different inode.
func (s *Store) lockEntry(dir string) (func(), error) {
	sum := sha256.Sum256([]byte(filepath.Base(dir)))
	locks := filepath.Join(s.root, "locks", "l3")
	if err := os.MkdirAll(locks, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(locks, fmt.Sprintf("%02x.lock", sum[0])), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("cache: lock entry %s: %w", filepath.Base(dir), err)
	}
	return func() {
		unlockFile(f)
		_ = f.Close()
	}, nil
}
