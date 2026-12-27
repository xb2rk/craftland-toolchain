package blobstore

import (
	"bytes"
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

// TryLockFile opens path (creating parents) and acquires a non-blocking
// exclusive OS lock on it. The returned release func unlocks and closes;
// the kernel also releases on process death. Used by Maintain/Put for
// per-entry publish-vs-remove serialization and by studiowrap for the
// cross-process project lock.
func TryLockFile(path string) (func(), bool) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, false
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false
	}
	ok, err := tryLock(f)
	if err != nil || !ok {
		_ = f.Close()
		return nil, false
	}
	return func() { _ = unlock(f); _ = f.Close() }, true
}

// acquirePublishLock serializes a Put rename against a concurrent
// remover of the same destination path. Removers hold the lock only
// for a stat+remove, so a short retry suffices; on persistent
// contention Put proceeds unlocked (rename is atomic and removers
// re-check modtime under the lock before deleting).
func (s *Store) acquirePublishLock(path string) func() {
	for attempt := 0; attempt < 100; attempt++ {
		if release, ok := TryLockFile(s.lockPath(path)); ok {
			return release
		}
		time.Sleep(time.Millisecond)
	}
	return nil
}

// integrityHeaderLen is the SHA-256 prefix framing every stored blob
// as [32]byte digest || payload. Session keys embed source digests
// ("parse:<hex>") but are not content hashes of the stored bytes, so
// integrity cannot be derived from the file name; the frame carries
// it. Entries written before framing fail the check and are removed
// (cache is rebuildable; no migration).
const integrityHeaderLen = 32

// Get reads one blob after checking size and SHA-256 integrity; corrupt or
// mismatched entries return false and are removed fail-closed.
func (s *Store) Get(key string) ([]byte, bool) {
	p, err := s.blobPath(key)
	if err != nil {
		return nil, false
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	if int64(len(raw)) > maxBlobBytes+integrityHeaderLen || len(raw) < integrityHeaderLen {
		_ = os.Remove(p)
		return nil, false
	}
	payload := raw[integrityHeaderLen:]
	sum := sha256.Sum256(payload)
	if !bytes.Equal(sum[:], raw[:integrityHeaderLen]) {
		_ = os.Remove(p)
		return nil, false
	}
	return payload, true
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
	sum := sha256.Sum256(data)
	framed := make([]byte, 0, integrityHeaderLen+len(data))
	framed = append(framed, sum[:]...)
	framed = append(framed, data...)
	if _, err := stage.Write(framed); err != nil {
		_ = stage.Close()
		_ = os.Remove(stageName)
		return err
	}
	if err := stage.Close(); err != nil {
		_ = os.Remove(stageName)
		return err
	}
	if release := s.acquirePublishLock(p); release != nil {
		defer release()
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
	if s.Policy.LogMaxFiles <= 1 {
		_ = os.Remove(base)
		return nil
	}
	// Shift retired logs up (name.1 is newest): .i-1 -> .i, oldest
	// beyond LogMaxFiles-1 dropped. Then retire the active log to
	// name.1; the next AppendLog recreates the active file. Removing
	// destinations first keeps Rename working on Windows.
	for i := s.Policy.LogMaxFiles - 1; i >= 2; i-- {
		src := fmt.Sprintf("%s.%d", base, i-1)
		dst := fmt.Sprintf("%s.%d", base, i)
		_ = os.Remove(dst)
		if _, err := os.Stat(src); err == nil {
			_ = os.Rename(src, dst)
		}
	}
	_ = os.Remove(fmt.Sprintf("%s.1", base))
	if err := os.Rename(base, fmt.Sprintf("%s.1", base)); err != nil && !os.IsNotExist(err) {
		return err
	}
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
	var total int64
	for _, e := range entries {
		total += e.size
	}
	removed := map[string]bool{}
	for _, e := range entries {
		if p.MaxAge > 0 && now.Sub(e.mod) > p.MaxAge {
			if s.removeIfUnchanged(e.path, e.mod) {
				removed[e.path] = true
				total -= e.size
			}
		}
	}
	for _, e := range entries {
		if total <= p.MaxBytes {
			break
		}
		if removed[e.path] {
			continue
		}
		if p.RecentUseGrace > 0 && now.Sub(e.mod) < p.RecentUseGrace {
			continue
		}
		if s.removeIfUnchanged(e.path, e.mod) {
			removed[e.path] = true
			total -= e.size
		}
	}
	return nil
}

// removeIfUnchanged deletes path under its publish lock, but only if
// the file still has exactly the snapshot modtime from the Maintain
// walk. A writer that republished the entry in between (new modtime)
// wins, closing the snapshot→remove TOCTOU window.
func (s *Store) removeIfUnchanged(path string, mod time.Time) bool {
	release, ok := TryLockFile(s.lockPath(path))
	if !ok {
		return false
	}
	defer release()
	st, err := os.Stat(path)
	if err != nil || !st.ModTime().Equal(mod) {
		return false
	}
	return os.Remove(path) == nil
}
