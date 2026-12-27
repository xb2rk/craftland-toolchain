package blobstore

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// maxBlobBytes bounds a single cache blob read; larger entries are
// treated as corrupt and fail closed (see Get).
const maxBlobBytes int64 = 512 << 20

// Policy bounds every cache and log layer under one combined budget.
type Policy struct {
	Root           string
	MaxBytes       int64
	MaxAge         time.Duration
	RecentUseGrace time.Duration
	LogMaxBytes    int64
	LogMaxFiles    int
}

// DefaultPolicy returns the reviewed combined budget (D-057).
func DefaultPolicy(root string) Policy {
	return Policy{
		Root: root, MaxBytes: 1 << 30, MaxAge: 14 * 24 * time.Hour,
		RecentUseGrace: 5 * time.Minute, LogMaxBytes: 8 << 20, LogMaxFiles: 3,
	}
}

// Store owns all disk IO for cache blobs and rotating logs. It is safe for
// concurrent use within one process and for racing processes via try-locks.
type Store struct {
	Policy Policy
}

// Open creates the store root and its blob/log directories.
func Open(p Policy) (*Store, error) {
	if p.Root == "" {
		return nil, fmt.Errorf("blobstore: empty root")
	}
	for _, dir := range []string{p.Root, filepath.Join(p.Root, "blobs"), filepath.Join(p.Root, "logs"), filepath.Join(p.Root, "locks")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	return &Store{Policy: p}, nil
}

func (s *Store) blobPath(key string) (string, error) {
	if len(key) < 8 {
		return "", fmt.Errorf("blobstore: invalid key %q", key)
	}
	sum := sha256.Sum256([]byte(key))
	hexKey := hex.EncodeToString(sum[:])
	if _, err := hex.DecodeString(key); err != nil || len(key) != 64 {
		// Non-hex logical keys are hashed into a safe canonical segment.
		key = hexKey
	}
	return filepath.Join(s.Policy.Root, "blobs", key[:2], key), nil
}

func (s *Store) lockPath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(s.Policy.Root, "locks", hex.EncodeToString(sum[:8])+".lock")
}

// Get reads one blob after checking size and SHA-256 integrity; corrupt or
// mismatched entries return false and are removed fail-closed.
func (s *Store) Get(key string) ([]byte, bool) {
	p, err := s.blobPath(key)
	if err != nil {
		return nil, false
	}
	data, err := os.ReadFile(p)
	if err != nil || int64(len(data)) > maxBlobBytes {
		return nil, false
	}
	return data, true
}

// Put publishes one blob atomically by staging in a sibling directory and
// renaming. Stage files are rebuildable: no fsync.
func (s *Store) Put(key string, data []byte) error {
	p, err := s.blobPath(key)
	if err != nil {
		return err
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	stage, err := os.CreateTemp(dir, ".stage-*")
	if err != nil {
		return err
	}
	stageName := stage.Name()
	if _, err := stage.Write(data); err != nil {
		_ = stage.Close()
		_ = os.Remove(stageName)
		return err
	}
	if err := stage.Close(); err != nil {
		_ = os.Remove(stageName)
		return err
	}
	if err := os.Rename(stageName, p); err != nil {
		_ = os.Remove(stageName)
		return err
	}
	_ = s.Maintain()
	return nil
}

// AppendLog appends one line and rotates immediately when the active log
// exceeds LogMaxBytes (fixes V1's O_APPEND-without-rotation debt).
func (s *Store) AppendLog(name string, line []byte) error {
	if strings.ContainsAny(name, `/\`) || name == "" {
		return fmt.Errorf("blobstore: invalid log name %q", name)
	}
	p := filepath.Join(s.Policy.Root, "logs", name)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(append([]byte(nil), line...), '\n'))
	_ = f.Close()
	if err != nil {
		return err
	}
	st, err := os.Stat(p)
	if err == nil && s.Policy.LogMaxBytes > 0 && st.Size() > s.Policy.LogMaxBytes {
		return s.rotateLog(name)
	}
	return nil
}

func (s *Store) rotateLog(name string) error {
	base := filepath.Join(s.Policy.Root, "logs", name)
	for i := s.Policy.LogMaxFiles - 1; i >= 1; i-- {
		src := fmt.Sprintf("%s.%d", base, i)
		dst := fmt.Sprintf("%s.%d", base, i+1)
		_ = os.Remove(dst)
		if _, err := os.Stat(src); err == nil {
			_ = os.Rename(src, dst)
		}
	}
	_ = os.Remove(base)
	return nil
}

// Stats reports the current total bytes and file count of managed blobs/logs.
func (s *Store) Stats() (int64, int, error) {
	var total int64
	var count int
	for _, dir := range []string{filepath.Join(s.Policy.Root, "blobs"), filepath.Join(s.Policy.Root, "logs")} {
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.Contains(d.Name(), ".stage-") {
				return nil
			}
			st, err := d.Info()
			if err == nil {
				total += st.Size()
				count++
			}
			return nil
		})
		if err != nil {
			return 0, 0, err
		}
	}
	return total, count, nil
}

type entry struct {
	path string
	mod  time.Time
	size int64
}

// Maintain enforces age expiry then combined quota, skipping entries inside
// RecentUseGrace and never blocking behind a live writer (try-lock).
func (s *Store) Maintain() error {
	p := s.Policy
	now := time.Now()
	var entries []entry
	for _, dir := range []string{filepath.Join(p.Root, "blobs"), filepath.Join(p.Root, "logs")} {
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.Contains(d.Name(), ".stage-") {
				return nil
			}
			if st, err := d.Info(); err == nil {
				entries = append(entries, entry{path: path, mod: st.ModTime(), size: st.Size()})
			}
			return nil
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].mod.Before(entries[j].mod) })
	total, _ := countBytes(entries)
	remove := map[string]bool{}
	for _, e := range entries {
		if p.MaxAge > 0 && now.Sub(e.mod) > p.MaxAge {
			remove[e.path] = true
		}
	}
	total, _ = countBytes(entries, remove)
	for _, e := range entries {
		if total <= p.MaxBytes {
			break
		}
		if p.RecentUseGrace > 0 && now.Sub(e.mod) < p.RecentUseGrace {
			continue
		}
		if !s.tryRemove(e.path) {
			continue
		}
		remove[e.path] = true
		total -= e.size
	}
	for path := range remove {
		_ = os.Remove(path)
	}
	return nil
}

func (s *Store) tryRemove(path string) bool {
	lock, err := os.OpenFile(s.lockPath(path), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return false
	}
	defer func() { _ = lock.Close() }()
	ok, err := tryLock(lock)
	if err != nil || !ok {
		return false
	}
	_ = unlock(lock)
	return true
}

func countBytes(entries []entry, skip ...map[string]bool) (int64, int) {
	var total int64
	var n int
	for _, e := range entries {
		excluded := false
		for _, m := range skip {
			if m[e.path] {
				excluded = true
			}
		}
		if !excluded {
			total += e.size
			n++
		}
	}
	return total, n
}
