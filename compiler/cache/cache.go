// Package cache implements the L3 exact-bundle artifact store shared by the
// compiler tooling and the thin wrapper.
//
// Entries are addressed by the full contract.BundleIdentity key and stored
// under <root>/v2/l3/<key-prefix>/<key>/.
// Restoring an entry verifies the identity, producer namespace, proof digests
// and exact file set before returning a bundle. Corrupt entries are removed
// and reported as errors so callers can rebuild fail-closed.
package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"craftland/compiler/contract"
	"craftland/compiler/internal/parallel"
)

const (
	entryFormat    = "craftland-cache-l3-v1"
	metadataName   = "entry.json"
	filesDirName   = "files"
	stringCollName = "StringCollection.json"
	// Layout: <root>/v2/l3/<key[:2]>/<key>/...
	l3DirName    = "v2/l3"
	manifestName = "ScriptManifest.json"
	maxMetaSize  = 4 << 20
	maxFileSize  = 512 << 20
	// Entries accessed recently are protected from prune so an in-flight
	// restore or a just-written entry is never deleted underneath its user.
	recentUseGrace = 5 * time.Minute
	// Orphan staging dirs/temp files from killed writers are swept by
	// Clean only once they are far older than any live write can be.
	orphanMaxAge = time.Hour
)

// Store is an L3 bundle cache rooted at a directory.
type Store struct {
	root string
}

// Open returns a cache store at root. The directory is created lazily on Put.
func Open(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("cache: empty root")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &Store{root: filepath.Clean(abs)}, nil
}

// EntryFilesDir returns the published files/ directory for identity,
// for callers that hardlink cache entries straight into an output
// tree instead of copying bytes. Hardlinking is safe for readers:
// the next Get re-verifies proof digests, so an output-side truncate
// through a shared inode is detected as corruption, never served.
func (s *Store) EntryFilesDir(id contract.BundleIdentity) (string, bool) {
	dir, err := s.entryDir(id)
	if err != nil {
		return "", false
	}
	filesDir := filepath.Join(dir, filesDirName)
	if info, err := os.Stat(filesDir); err != nil || !info.IsDir() {
		return "", false
	}
	return filesDir, true
}

// Root returns the absolute cache root.
func (s *Store) Root() string {
	if s == nil {
		return ""
	}
	return s.root
}

type entryMeta struct {
	Format          string                    `json:"format"`
	Identity        contract.BundleIdentity   `json:"identity"`
	Producer        string                    `json:"producer"`
	ProducerVersion string                    `json:"producerVersion"`
	Proof           contract.Proof            `json:"proof"`
	Validation      contract.ValidationResult `json:"validation"`
	Diagnostics     []contract.Diagnostic     `json:"diagnostics,omitempty"`
}

var errCorruptEntry = errors.New("cache: corrupt entry")

// Get looks up want in the producer namespace. A missing entry returns
// (zero, false, nil). A corrupt or mismatched entry is removed and reported
// as an error with hit=false. Reads are lock-free: published entries are
// immutable (writers only ever rename a complete staging dir into place),
// so a reader can never block behind — or be blocked by — a writer.
func (s *Store) Get(want contract.BundleIdentity) (contract.VerifiedBundle, bool, error) {
	dir, err := s.entryDir(want)
	if err != nil {
		return contract.VerifiedBundle{}, false, err
	}
	return restoreEntry(dir, want)
}

// restoreEntry verifies and returns the published entry at dir, if any.
// Only proof/format failures or a missing part of an existing entry justify
// removing the published directory, and the removal is guarded by the
// directory mtime captured before the read: if a writer replaced the entry
// mid-read, the fresh entry is retried instead of being deleted.
func restoreEntry(dir string, want contract.BundleIdentity) (contract.VerifiedBundle, bool, error) {
	for attempt := 0; attempt < 2; attempt++ {
		before, err := os.Stat(dir)
		if err != nil {
			if os.IsNotExist(err) {
				return contract.VerifiedBundle{}, false, nil
			}
			return contract.VerifiedBundle{}, false, err
		}
		if !before.IsDir() {
			_ = os.RemoveAll(dir)
			return contract.VerifiedBundle{}, false, fmt.Errorf("%w %s: entry path is not a directory", errCorruptEntry, want.Key)
		}
		bundle, err := loadEntry(dir, want)
		if err == nil {
			now := time.Now()
			_ = os.Chtimes(dir, now, now)
			return bundle, true, nil
		}
		var ioErr *os.PathError
		if errors.As(err, &ioErr) && !os.IsNotExist(err) {
			return contract.VerifiedBundle{}, false, fmt.Errorf("cache: read entry %s: %w", want.Key, err)
		}
		if os.IsNotExist(err) {
			// A part vanished mid-read: maintenance may be removing this
			// entry right now (a clean miss), or a writer is replacing it.
			if _, serr := os.Stat(dir); serr != nil {
				if os.IsNotExist(serr) {
					return contract.VerifiedBundle{}, false, nil
				}
				return contract.VerifiedBundle{}, false, fmt.Errorf("cache: read entry %s: %w", want.Key, err)
			}
		}
		cur, serr := os.Stat(dir)
		if serr != nil {
			if os.IsNotExist(serr) {
				return contract.VerifiedBundle{}, false, nil
			}
			return contract.VerifiedBundle{}, false, fmt.Errorf("cache: remove corrupt entry %s (%v): %w", want.Key, err, serr)
		}
		if !cur.ModTime().Equal(before.ModTime()) && attempt == 0 {
			continue // replaced mid-read; retry against the fresh entry
		}
		// Best-effort: a concurrent reader/writer may hold handles under the
		// dir (Windows denies the unlink then). The corrupt verdict stands
		// either way; the next writer's commit loop clears any remainder.
		_ = os.RemoveAll(dir)
		return contract.VerifiedBundle{}, false, fmt.Errorf("%w %s: %w", errCorruptEntry, want.Key, err)
	}
	return contract.VerifiedBundle{}, false, fmt.Errorf("%w %s: entry kept changing", errCorruptEntry, want.Key)
}

// Put stores a verified bundle atomically. Only bundles with a valid
// identity, matching producer fields, valid independent-validation verdict
// and verifying proof are accepted.
func (s *Store) Put(bundle contract.VerifiedBundle) error {
	if s == nil {
		return fmt.Errorf("cache: nil store")
	}
	if err := validateBundle(bundle); err != nil {
		return err
	}
	dir, err := s.entryDir(bundle.Identity)
	if err != nil {
		return err
	}
	if _, hit, err := restoreEntry(dir, bundle.Identity); hit {
		return nil
	} else if err != nil && !errors.Is(err, errCorruptEntry) {
		return err
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".stage-")
	if err != nil {
		return err
	}
	keepStage := false
	defer func() {
		if !keepStage {
			_ = os.RemoveAll(stage)
		}
	}()
	meta := entryMeta{
		Format:          entryFormat,
		Identity:        bundle.Identity,
		Producer:        bundle.Producer,
		ProducerVersion: bundle.ProducerVersion,
		Proof:           bundle.Proof,
		Validation:      bundle.Validation,
		Diagnostics:     bundle.Diagnostics,
	}
	metaBytes, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	metaBytes = append(metaBytes, '\n')
	if err := writeCacheFile(filepath.Join(stage, metadataName), metaBytes); err != nil {
		return err
	}
	filesDir := filepath.Join(stage, filesDirName)
	if err := os.Mkdir(filesDir, 0o755); err != nil {
		return err
	}
	names := sortedFileNames(bundle.Files)
	// File writes are independent: run them in parallel. There is no
	// fsync — entries are rebuildable cache, integrity comes from the
	// atomic rename publish plus proof verification on restore, and
	// per-file sync on Windows/NTFS dominated Put latency for no
	// durability benefit a cache needs.
	var putMu sync.Mutex
	var putErr error
	parallel.ForContext(context.Background(), parallel.DefaultWorkers(), len(names), func(_, j int) {
		name := names[j]
		if err := writeCacheFile(filepath.Join(filesDir, name), bundle.Files[name]); err != nil {
			putMu.Lock()
			if putErr == nil {
				putErr = fmt.Errorf("cache: write %s: %w", name, err)
			}
			putMu.Unlock()
		}
	})
	if putErr != nil {
		return putErr
	}

	// Publish lock-free: entries are immutable once renamed into place, so
	// writers recheck at the commit point instead of holding a lock across
	// the whole stage write. Concurrent publishers of the same identity
	// race here; exactly one rename lands and the rest observe a valid hit
	// on retry. Losing the race is success — the deferred cleanup discards
	// the losing staging dir.
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		_, hit, rerr := restoreEntry(dir, bundle.Identity)
		if hit {
			return nil
		}
		if rerr != nil && !errors.Is(rerr, errCorruptEntry) {
			return rerr
		}
		if rerr != nil {
			// Corrupt remainder (best-effort; a racing reader may deny the
			// unlink on Windows, the next retry rechecks anyway).
			_ = os.RemoveAll(dir)
		}
		if renameErr = os.Rename(stage, dir); renameErr == nil {
			keepStage = true
			return nil
		}
		time.Sleep(time.Duration(attempt+1) * 10 * time.Millisecond)
	}
	if _, hit, _ := restoreEntry(dir, bundle.Identity); hit {
		return nil
	}
	return fmt.Errorf("cache: publish entry %s: %w", bundle.Identity.Key, renameErr)
}

// Stats summarizes the L3 bundle store. Corrupt entries are counted by
// size/directory but are not validated or removed by Stats; callers that
// need fail-closed cleanup should use Get or Clean explicitly.
type Stats struct {
	Entries int       `json:"entries"`
	Bytes   int64     `json:"bytes"`
	Oldest  time.Time `json:"oldest,omitempty"`
	Newest  time.Time `json:"newest,omitempty"`
}

type cacheEntry struct {
	dir   string
	bytes int64
	mod   time.Time
}

func (s *Store) entries() ([]cacheEntry, error) {
	if s == nil {
		return nil, fmt.Errorf("cache: nil store")
	}
	root := filepath.Join(s.root, l3DirName)
	var out []cacheEntry
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if path == root {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".stage-") {
			return filepath.SkipDir
		}
		if _, err := os.Stat(filepath.Join(path, metadataName)); err != nil {
			return nil
		}
		size, err := dirSize(path)
		if err != nil {
			if os.IsNotExist(err) {
				return filepath.SkipDir
			}
			return err
		}
		info, err := d.Info()
		if err != nil {
			if os.IsNotExist(err) {
				return filepath.SkipDir
			}
			return err
		}
		out = append(out, cacheEntry{dir: filepath.Clean(path), bytes: size, mod: info.ModTime()})
		return filepath.SkipDir
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Stats returns the current entry count, total bytes and access/modification
// time range of the L3 bundle store.
func (s *Store) Stats() (Stats, error) {
	entries, err := s.entries()
	if err != nil {
		return Stats{}, err
	}
	var stats Stats
	for _, entry := range entries {
		stats.Entries++
		stats.Bytes += entry.bytes
		if stats.Oldest.IsZero() || entry.mod.Before(stats.Oldest) {
			stats.Oldest = entry.mod
		}
		if stats.Newest.IsZero() || entry.mod.After(stats.Newest) {
			stats.Newest = entry.mod
		}
	}
	return stats, nil
}

// Clean removes every L3 bundle entry and returns how many entries and bytes
// were removed. Lock files, telemetry and unrelated cache layers are
// preserved. It also sweeps orphaned staging dirs/temp files left by killed
// writers once they are older than orphanMaxAge; the sweep is not counted in
// the returned entry totals.
func (s *Store) Clean() (removed int, freed int64, err error) {
	s.sweepOrphans()
	entries, err := s.entries()
	if err != nil {
		return 0, 0, err
	}
	for _, entry := range entries {
		_, deleted, err := s.removeEntry(entry, false)
		if err != nil {
			return removed, freed, err
		}
		if deleted {
			removed++
			freed += entry.bytes
		}
	}
	return removed, freed, nil
}

// sweepOrphans deletes staging dirs and temp files matching the writer
// naming schemes once they are older than orphanMaxAge. It is best-effort:
// every error is ignored so maintenance can never fail on debris cleanup.
func (s *Store) sweepOrphans() {
	cutoff := time.Now().Add(-orphanMaxAge)
	_ = filepath.WalkDir(s.root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if path == s.root {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || info.ModTime().After(cutoff) {
			return nil
		}
		name := d.Name()
		if d.IsDir() && strings.HasPrefix(name, ".stage-") {
			_ = os.RemoveAll(path)
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(name, ".tmp") &&
			(strings.HasPrefix(name, ".cache-") || strings.HasPrefix(name, ".parse-")) {
			_ = os.Remove(path)
		}
		return nil
	})
}

// Prune removes oldest entries, skipping entries accessed within
// recentUseGrace, until the total bytes of cached entries are at most
// maxBytes or only protected entries remain. It returns how many entries
// were removed and bytes freed.
func (s *Store) Prune(maxBytes int64) (removed int, freed int64, err error) {
	if s == nil {
		return 0, 0, fmt.Errorf("cache: nil store")
	}
	if maxBytes < 0 {
		return 0, 0, fmt.Errorf("cache: negative byte budget")
	}
	entries, err := s.entries()
	if err != nil {
		return 0, 0, err
	}
	var total int64
	for _, entry := range entries {
		total += entry.bytes
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].mod.Equal(entries[j].mod) {
			return entries[i].dir < entries[j].dir
		}
		return entries[i].mod.Before(entries[j].mod)
	})
	for _, entry := range entries {
		if total <= maxBytes {
			break
		}
		reclaimed, deleted, err := s.removeEntry(entry, true)
		if err != nil {
			return removed, freed, err
		}
		total -= reclaimed
		if deleted {
			removed++
			freed += reclaimed
		}
	}
	return removed, freed, nil
}

// Maintenance try-locks the entry stripe and rechecks last use before
// pruning an entry found by an earlier directory walk. A busy stripe means
// a writer may be publishing that entry right now, so the entry is skipped
// instead of blocking: maintenance must never hang behind a live compile.
func (s *Store) removeEntry(entry cacheEntry, protectRecent bool) (reclaimed int64, deleted bool, err error) {
	lk, busy, err := s.tryLockEntry(entry.dir)
	if err != nil {
		return 0, false, err
	}
	if busy {
		return 0, false, nil
	}
	defer func() { _ = lk.Release() }()
	info, err := os.Stat(entry.dir)
	if os.IsNotExist(err) {
		return entry.bytes, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if protectRecent && time.Since(info.ModTime()) < recentUseGrace {
		return 0, false, nil
	}
	if err := os.RemoveAll(entry.dir); err != nil {
		return 0, false, err
	}
	return entry.bytes, true, nil
}

func validateBundle(bundle contract.VerifiedBundle) error {
	if err := contract.VerifyIdentity(bundle.Identity); err != nil {
		return fmt.Errorf("cache: %w", err)
	}
	if bundle.Producer != bundle.Identity.Producer || bundle.ProducerVersion != bundle.Identity.ProducerVersion {
		return fmt.Errorf("cache: producer metadata does not match identity")
	}
	if !bundle.Validation.Valid {
		return fmt.Errorf("cache: refusing unvalidated bundle")
	}
	if bundle.Proof.Identity != bundle.Identity {
		return fmt.Errorf("cache: proof identity differs from bundle identity")
	}
	if bundle.Proof.Version != contract.ValidatorVersion {
		return fmt.Errorf("cache: unsupported proof version %q", bundle.Proof.Version)
	}
	if len(bundle.Files) == 0 {
		return fmt.Errorf("cache: empty bundle")
	}
	if _, ok := bundle.Files[manifestName]; !ok {
		return fmt.Errorf("cache: bundle missing %s", manifestName)
	}
	for name := range bundle.Files {
		if err := ValidateFileName(name); err != nil {
			return err
		}
	}
	if err := contract.VerifyProof(bundle.Proof, bundle.Files); err != nil {
		return fmt.Errorf("cache: invalid proof: %w", err)
	}
	return nil
}

func (s *Store) entryDir(id contract.BundleIdentity) (string, error) {
	if err := contract.VerifyIdentity(id); err != nil {
		return "", fmt.Errorf("cache: %w", err)
	}
	if !safeSegment(id.Producer) || !safeSegment(id.ProducerVersion) {
		return "", fmt.Errorf("cache: invalid producer namespace")
	}
	if len(id.Key) != 64 {
		return "", fmt.Errorf("cache: invalid identity key")
	}
	for _, c := range id.Key {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "", fmt.Errorf("cache: invalid identity key")
		}
	}
	return filepath.Join(s.root, l3DirName, id.Key[:2], id.Key), nil
}

func safeSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

// ValidateFileName rejects empty, traversal, unsupported or reserved output
// names. StringCollection.json is editor state and never belongs in a cached
// or emitted bundle.
func ValidateFileName(name string) error {
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name ||
		!filepath.IsLocal(name) || strings.ContainsAny(name, `/\:`) {
		return fmt.Errorf("cache: unsafe bundle file name %q", name)
	}
	for _, c := range name {
		if c < 0x20 || c == 0x7f {
			return fmt.Errorf("cache: unsafe bundle file name %q", name)
		}
	}
	if strings.EqualFold(name, stringCollName) {
		return fmt.Errorf("cache: refusing %s in bundle", stringCollName)
	}
	if name == metadataName {
		return fmt.Errorf("cache: reserved bundle file name %q", name)
	}
	return nil
}

func loadEntry(dir string, want contract.BundleIdentity) (contract.VerifiedBundle, error) {
	metaPath := filepath.Join(dir, metadataName)
	info, err := os.Stat(metaPath)
	if err != nil {
		return contract.VerifiedBundle{}, err
	}
	if info.IsDir() || info.Size() > maxMetaSize {
		return contract.VerifiedBundle{}, fmt.Errorf("invalid metadata file")
	}
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return contract.VerifiedBundle{}, err
	}
	var meta entryMeta
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&meta); err != nil {
		return contract.VerifiedBundle{}, fmt.Errorf("metadata: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err == nil {
			return contract.VerifiedBundle{}, fmt.Errorf("metadata has trailing data")
		}
		return contract.VerifiedBundle{}, fmt.Errorf("metadata: %w", err)
	}
	if meta.Format != entryFormat {
		return contract.VerifiedBundle{}, fmt.Errorf("unsupported entry format %q", meta.Format)
	}
	if err := contract.VerifyIdentity(meta.Identity); err != nil {
		return contract.VerifiedBundle{}, err
	}
	if meta.Identity != want {
		return contract.VerifiedBundle{}, fmt.Errorf("identity mismatch")
	}
	if meta.Producer != meta.Identity.Producer || meta.ProducerVersion != meta.Identity.ProducerVersion {
		return contract.VerifiedBundle{}, fmt.Errorf("producer metadata mismatch")
	}
	if !meta.Validation.Valid {
		return contract.VerifiedBundle{}, fmt.Errorf("entry validation is not valid")
	}
	if meta.Proof.Identity != meta.Identity {
		return contract.VerifiedBundle{}, fmt.Errorf("proof identity mismatch")
	}
	if meta.Proof.Version != contract.ValidatorVersion {
		return contract.VerifiedBundle{}, fmt.Errorf("unsupported proof version %q", meta.Proof.Version)
	}
	if len(meta.Proof.Files) == 0 {
		return contract.VerifiedBundle{}, fmt.Errorf("empty proof file set")
	}
	if _, ok := meta.Proof.Files[manifestName]; !ok {
		return contract.VerifiedBundle{}, fmt.Errorf("proof missing %s", manifestName)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return contract.VerifiedBundle{}, err
	}
	for _, e := range entries {
		if e.Name() != metadataName && e.Name() != filesDirName {
			return contract.VerifiedBundle{}, fmt.Errorf("unexpected archive entry %q", e.Name())
		}
	}
	filesDir := filepath.Join(dir, filesDirName)
	fileEntries, err := os.ReadDir(filesDir)
	if err != nil {
		return contract.VerifiedBundle{}, err
	}
	if len(fileEntries) != len(meta.Proof.Files) {
		return contract.VerifiedBundle{}, fmt.Errorf("file count mismatch")
	}
	files := make(map[string][]byte, len(meta.Proof.Files))
	for _, e := range fileEntries {
		name := e.Name()
		if e.IsDir() {
			return contract.VerifiedBundle{}, fmt.Errorf("unexpected directory %q", name)
		}
		if err := ValidateFileName(name); err != nil {
			return contract.VerifiedBundle{}, err
		}
		if _, expected := meta.Proof.Files[name]; !expected {
			return contract.VerifiedBundle{}, fmt.Errorf("unexpected file %q", name)
		}
		info, err := e.Info()
		if err != nil {
			return contract.VerifiedBundle{}, err
		}
		if info.Size() > maxFileSize {
			return contract.VerifiedBundle{}, fmt.Errorf("file %q too large", name)
		}
		data, err := os.ReadFile(filepath.Join(filesDir, name))
		if err != nil {
			return contract.VerifiedBundle{}, err
		}
		files[name] = data
	}
	if err := contract.VerifyProof(meta.Proof, files); err != nil {
		return contract.VerifiedBundle{}, err
	}
	return contract.VerifiedBundle{
		Identity:        meta.Identity,
		Producer:        meta.Producer,
		ProducerVersion: meta.ProducerVersion,
		Files:           files,
		Proof:           meta.Proof,
		Diagnostics:     meta.Diagnostics,
		Validation:      meta.Validation,
	}, nil
}

func sortedFileNames(files map[string][]byte) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// writeCacheFile writes one staging file without fsync. Safe here
// because cache entries are rebuildable: the staging dir is published
// by atomic rename only when complete, and every restore re-verifies
// proof digests, so a torn write can only ever become a detected miss.
func writeCacheFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func dirSize(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	return total, err
}
