// Package blobstore is the single bounded IO boundary for cache
// blobs: content-keyed entries, atomic publish
// via staging-file rename, integrity framing (fail-closed reads
// delete corrupt entries), try-lock publish/removal so racing
// processes skip instead of blocking, and age+quota eviction
// (Maintain). It holds no compiler semantics: keys are opaque
// strings built by callers (see DiskCacheKey), payloads are
// opaque bytes. Callers own key construction and rotation
// policy choices beyond the bounds here.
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
	"sync"
	"time"
)

// maxBlobBytes bounds a single cache blob read; larger entries
// are treated as corrupt and fail closed (see Get).
const maxBlobBytes int64 = 512 << 20

// integrityHeaderLen is the SHA-256 prefix framing every stored
// blob as [32]byte digest || payload. Session keys embed source
// digests but are not content hashes of the stored bytes, so
// integrity cannot be derived from the file name; the frame
// carries it. Corrupt entries fail the check and are removed
// (cache is rebuildable; no migration).
const integrityHeaderLen = 32

// staleLockAfter is how old a lock file must be before a waiter
// may steal it. Publish critical sections are milliseconds; a
// lock older than this belongs to a dead process.
const staleLockAfter = 30 * time.Second

// Policy bounds the cache under one combined budget.
type Policy struct {
	Root           string
	MaxBytes       int64
	MaxAge         time.Duration
	RecentUseGrace time.Duration
}

// DefaultPolicy returns the reviewed combined budget:
// 1 GiB total, 14-day age expiry, 5-minute grace protecting
// just-written entries from quota eviction.
func DefaultPolicy(root string) Policy {
	return Policy{
		Root: root, MaxBytes: 1 << 30, MaxAge: 14 * 24 * time.Hour,
		RecentUseGrace: 5 * time.Minute,
	}
}

// Store owns all disk IO for cache blobs. It is safe for
// concurrent use within one process and for racing processes
// via try-locks.
type Store struct {
	Policy Policy

	mu     sync.Mutex
	total  int64
	hits   int64
	misses int64
	stores int64
}

// Open creates the store root and its blob/lock directories and
// seeds the in-process byte total from one walk (the quota is a
// soft bound; other processes may publish concurrently).
func Open(p Policy) (*Store, error) {
	if p.Root == "" {
		return nil, fmt.Errorf("blobstore: empty root")
	}
	for _, dir := range []string{p.Root, filepath.Join(p.Root, "blobs"), filepath.Join(p.Root, "locks")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	s := &Store{Policy: p}
	total, _, err := s.statsLocked()
	if err != nil {
		return nil, err
	}
	s.total = total
	return s, nil
}

// DiskCacheKey derives a cache key from ordered parts (byte
// format is part of the cache contract): SHA-256 over
// length-prefixed parts, hex-encoded. Callers pass a format
// version as the first part so format changes bust cleanly.
func DiskCacheKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s\x00", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func isHexKey(key string) bool {
	if len(key) < 8 {
		return false
	}
	for _, c := range key {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// keyHex maps a logical key to its canonical hex segment:
// already-hex keys pass through, everything else is hashed.
func keyHex(key string) string {
	if isHexKey(key) {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func (s *Store) blobPath(key string) (string, error) {
	if len(key) < 8 {
		return "", fmt.Errorf("blobstore: invalid key %q", key)
	}
	hexKey := keyHex(key)
	return filepath.Join(s.Policy.Root, "blobs", hexKey[:2], hexKey[2:]+".bin"), nil
}

func (s *Store) lockPath(key string) string {
	return filepath.Join(s.Policy.Root, "locks", keyHex(key)+".lock")
}

// tryLockFile creates the lock file exclusively; ok=false means
// a live holder owns it. A lock older than staleLockAfter is
// stolen (removed and recreated) — a crashed holder must not
// wedge the cache forever.
func tryLockFile(path string) (release func(), ok bool) {
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			f.Close()
			return func() { os.Remove(path) }, true
		}
		if !os.IsExist(err) {
			return nil, false
		}
		st, statErr := os.Stat(path)
		if statErr != nil {
			return nil, false
		}
		if time.Since(st.ModTime()) < staleLockAfter {
			return nil, false
		}
		os.Remove(path) // steal a stale lock, then retry create
	}
	return nil, false
}

// Has reports whether a complete blob exists for key (used by
// dedup callers to skip re-publishing identical content).
// Existence implies completeness: publishes rename atomically.
func (s *Store) Has(key string) bool {
	path, err := s.blobPath(key)
	if err != nil {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && st.Size() >= integrityHeaderLen
}

// Get reads one blob after checking size and SHA-256 integrity;
// corrupt or mismatched entries return miss and are removed
// fail-closed.
func (s *Store) Get(key string) ([]byte, bool) {
	path, err := s.blobPath(key)
	if err != nil {
		s.addMiss()
		return nil, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		s.addMiss()
		return nil, false
	}
	if int64(len(raw)) > maxBlobBytes+integrityHeaderLen || len(raw) < integrityHeaderLen {
		os.Remove(path)
		s.addMiss()
		return nil, false
	}
	payload := raw[integrityHeaderLen:]
	sum := sha256.Sum256(payload)
	if !bytes.Equal(sum[:], raw[:integrityHeaderLen]) {
		os.Remove(path)
		s.addMiss()
		return nil, false
	}
	s.mu.Lock()
	s.hits++
	s.mu.Unlock()
	return payload, true
}

// Put publishes one blob atomically: stage in the destination
// directory, then rename under the entry's try-lock. A writer
// that cannot take the lock skips the publish (returns nil) —
// cache writes never block or fail a compile. Oversized
// payloads are rejected with an error.
func (s *Store) Put(key string, payload []byte) error {
	if int64(len(payload)) > maxBlobBytes {
		return fmt.Errorf("blobstore: payload %d bytes exceeds blob bound %d", len(payload), maxBlobBytes)
	}
	path, err := s.blobPath(key)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	release, ok := tryLockFile(s.lockPath(key))
	if !ok {
		return nil // busy entry: skip publish, never block
	}
	defer release()
	stage, err := os.CreateTemp(dir, ".stage-*")
	if err != nil {
		return err
	}
	stageName := stage.Name()
	sum := sha256.Sum256(payload)
	if _, err := stage.Write(sum[:]); err != nil {
		stage.Close()
		os.Remove(stageName)
		return err
	}
	if _, err := stage.Write(payload); err != nil {
		stage.Close()
		os.Remove(stageName)
		return err
	}
	if err := stage.Close(); err != nil {
		os.Remove(stageName)
		return err
	}
	if err := os.Rename(stageName, path); err != nil {
		os.Remove(stageName)
		return err
	}
	s.mu.Lock()
	s.stores++
	s.total += int64(len(payload)) + integrityHeaderLen
	total := s.total
	s.mu.Unlock()
	if s.Policy.MaxBytes > 0 && total > s.Policy.MaxBytes {
		_ = s.Maintain()
	}
	return nil
}

func (s *Store) addMiss() {
	s.mu.Lock()
	s.misses++
	s.mu.Unlock()
}

// Counters returns in-process hit/miss/store counts since Open.
func (s *Store) Counters() (hits, misses, stores int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits, s.misses, s.stores
}

// Stats reports the current total bytes and file count of
// managed blobs.
func (s *Store) Stats() (int64, int, error) {
	return s.statsLocked()
}

func (s *Store) statsLocked() (int64, int, error) {
	var total int64
	var count int
	dir := filepath.Join(s.Policy.Root, "blobs")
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
	return total, count, nil
}

type entry struct {
	path string
	mod  time.Time
	size int64
}

// Maintain enforces age expiry then quota, oldest first,
// skipping entries inside RecentUseGrace and never blocking
// behind a live writer (try-lock). Entries are removed only if
// their modtime still matches the snapshot (a republish in
// between wins).
func (s *Store) Maintain() error {
	p := s.Policy
	now := time.Now()
	var entries []entry
	dir := filepath.Join(p.Root, "blobs")
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.Contains(d.Name(), ".stage-") {
			return nil
		}
		if st, err := d.Info(); err == nil {
			entries = append(entries, entry{path: path, mod: st.ModTime(), size: st.Size()})
		}
		return nil
	})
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
		if p.MaxBytes <= 0 || total <= p.MaxBytes {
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
	s.mu.Lock()
	s.total = total
	s.mu.Unlock()
	return nil
}

// removeIfUnchanged deletes path under its publish lock, but
// only if the file still has exactly the snapshot modtime from
// the Maintain walk. A writer that republished the entry in
// between (new modtime) wins, closing the snapshot→remove
// TOCTOU window. The lock file is derived from the blob path's
// hex segment so it matches the writer's lockPath.
func (s *Store) removeIfUnchanged(path string, mod time.Time) bool {
	rel, err := filepath.Rel(filepath.Join(s.Policy.Root, "blobs"), path)
	if err != nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) != 2 {
		return false
	}
	lockPath := filepath.Join(s.Policy.Root, "locks", parts[0]+parts[1][:len(parts[1])-4]+".lock")
	release, ok := tryLockFile(lockPath)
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
