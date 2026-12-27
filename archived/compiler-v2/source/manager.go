// Package source is the single IO boundary for project assets and EditorGen
// bytes. It reads every FC source file exactly once, stores content plus a
// SHA-256 digest, and exposes case-insensitive lookup separated by origin.
// Everything downstream consumes these pinned bytes; no later stage re-reads
// the disk. Only .fcg/.fcc/.fcgt and EditorGenSymbol.json are FC inputs;
// binary assets and live editor state (StringCollection.json) are ignored.
package source

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"craftland/compiler-v2/contract"
)

const (
	defaultMaxFileBytes  int64 = 64 << 20  // single FC source cap
	defaultMaxTotalBytes int64 = 512 << 20 // combined project snapshot cap
)

// SourceKind distinguishes project assets from generated EditorGen files.
type SourceKind uint8

const (
	KindAsset SourceKind = iota + 1
	KindEditorGen
)

// SourceKey is the typed lookup key for one pinned file.
type SourceKey struct {
	Kind SourceKind
	Path string
}

// File is one immutable source snapshot with its content digest.
type File struct {
	Path   string
	Kind   SourceKind
	Bytes  []byte
	Digest contract.Hash256
}

// Options describes the roots to load. Paths and budgets are adapter-supplied;
// this package reads no environment variables.
type Options struct {
	AssetsDir     string
	EditorGenDir  string
	Workers       int
	MaxFileBytes  int64 // <=0 selects defaultMaxFileBytes
	MaxTotalBytes int64 // <=0 selects defaultMaxTotalBytes
}

type target struct {
	abs  string
	rel  string
	kind SourceKind
}

// registrationIDPrefix is the spelling used by Studio's EditorGenSymbol.json
// for volatile per-session registration IDs (V1 evidence:
// compiler/internal/generation/config.go:RegistrationIDPrefix).
const registrationIDPrefix = "EDITOR_GEN_RESOURCE_REGISTERATION_ID"

// Manager holds the pinned bytes of one project snapshot.
type Manager struct {
	files               []File
	byKey               map[SourceKey]int
	byPath              map[string]int   // Asset wins when the same relative path exists in both roots
	fingerprint         contract.Hash256 // raw bytes, for audit
	semanticFingerprint contract.Hash256 // normalized EditorGen noise, for identity
}

type fileReader func(string) ([]byte, error)

// Load reads every FC source file under AssetsDir and EditorGenDir exactly once.
func Load(ctx context.Context, opts Options) (*Manager, error) {
	return load(ctx, opts, os.ReadFile)
}

func load(ctx context.Context, opts Options, read fileReader) (*Manager, error) {
	if opts.Workers < 1 {
		opts.Workers = 1
	}
	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = defaultMaxFileBytes
	}
	if opts.MaxTotalBytes <= 0 {
		opts.MaxTotalBytes = defaultMaxTotalBytes
	}
	var targets []target
	var total int64
	for _, root := range []struct {
		dir  string
		kind SourceKind
	}{{opts.AssetsDir, KindAsset}, {opts.EditorGenDir, KindEditorGen}} {
		if root.dir == "" {
			continue
		}
		found, bytes, err := discover(root.dir, root.kind, opts.MaxFileBytes, opts.MaxTotalBytes-total)
		if err != nil {
			return nil, err
		}
		total += bytes
		targets = append(targets, found...)
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].kind != targets[j].kind {
			return targets[i].kind < targets[j].kind
		}
		return targets[i].rel < targets[j].rel
	})

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	slots := make([]File, len(targets))
	workers := opts.Workers
	if workers > len(targets) {
		workers = len(targets)
	}
	if workers < 1 {
		workers = 1
	}
	errCh := make(chan error, workers)
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if err := ctx.Err(); err != nil {
					errCh <- err
					cancel()
					return
				}
				t := targets[idx]
				data, err := read(t.abs)
				if err != nil {
					errCh <- fmt.Errorf("source: read %s: %w", t.rel, err)
					cancel()
					return
				}
				if int64(len(data)) > opts.MaxFileBytes {
					errCh <- fmt.Errorf("source: %s exceeds file size cap", t.rel)
					cancel()
					return
				}
				slots[idx] = File{Path: t.rel, Kind: t.kind, Bytes: data, Digest: sha256.Sum256(data)}
			}
		}()
	}
producer:
	for i := range targets {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break producer
		}
	}
	close(jobs)
	wg.Wait()
	close(errCh)
	if err := <-errCh; err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err // pre-cancelled parent context with zero jobs
	}

	m := &Manager{
		files:  slots,
		byKey:  make(map[SourceKey]int, len(slots)),
		byPath: make(map[string]int, len(slots)),
	}
	h := sha256.New()
	hs := sha256.New()
	for i, f := range slots {
		norm := normalizeKey(f.Path)
		m.byKey[SourceKey{Kind: f.Kind, Path: norm}] = i
		if _, exists := m.byPath[norm]; !exists {
			m.byPath[norm] = i
		}
		var prefix [5]byte
		prefix[0] = byte(f.Kind)
		binary.BigEndian.PutUint32(prefix[1:], uint32(len(f.Path)))
		for _, w := range []interface{ Write([]byte) (int, error) }{h, hs} {
			_, _ = w.Write(prefix[:])
			_, _ = w.Write([]byte(f.Path))
		}
		_, _ = h.Write(f.Digest[:])
		semantic := f.Digest
		if f.Kind == KindEditorGen && strings.EqualFold(filepath.Base(f.Path), "EditorGenSymbol.json") {
			semantic = sha256.Sum256(normalizeEditorGenSymbol(f.Bytes))
		}
		_, _ = hs.Write(semantic[:])
	}
	copy(m.fingerprint[:], h.Sum(nil))
	copy(m.semanticFingerprint[:], hs.Sum(nil))
	return m, nil
}

// normalizeEditorGenSymbol collapses volatile registration ID suffixes to a
// constant byte so no-op Studio regen does not bust bundle identity. Only
// EditorGenSymbol.json is normalized; any real semantic content change still
// alters the digest.
func normalizeEditorGenSymbol(data []byte) []byte {
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); {
		if bytes.HasPrefix(data[i:], []byte(registrationIDPrefix)) {
			out = append(out, registrationIDPrefix...)
			out = append(out, 'X')
			i += len(registrationIDPrefix)
			for i < len(data) && isAlnum(data[i]) {
				i++
			}
			continue
		}
		out = append(out, data[i])
		i++
	}
	return out
}

func isAlnum(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func discover(root string, kind SourceKind, maxFile, remaining int64) ([]target, int64, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, 0, fmt.Errorf("source: %w", err)
	}
	if !info.IsDir() {
		return nil, 0, fmt.Errorf("source: %s is not a directory", root)
	}
	var out []target
	var total int64
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !isFCSource(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > maxFile {
			return fmt.Errorf("source: %s exceeds file size cap (%d > %d)", path, info.Size(), maxFile)
		}
		total += info.Size()
		if total > remaining {
			return fmt.Errorf("source: total snapshot budget exceeded in %s", root)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out = append(out, target{abs: path, rel: filepath.ToSlash(rel), kind: kind})
		return nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("source: walk %s: %w", root, err)
	}
	return out, total, nil
}

func isFCSource(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".fcg" || ext == ".fcc" || ext == ".fcgt" ||
		strings.EqualFold(name, "EditorGenSymbol.json")
}

// GetKind returns the pinned file for one origin and project-relative path,
// using Windows case-insensitive and separator-insensitive matching.
func (m *Manager) GetKind(kind SourceKind, path string) (File, bool) {
	if m == nil {
		return File{}, false
	}
	idx, ok := m.byKey[SourceKey{Kind: kind, Path: normalizeKey(path)}]
	if !ok {
		return File{}, false
	}
	return m.files[idx], true
}

// Get returns the file by path, preferring KindAsset when both roots declare
// the same relative path. Use GetKind when origin matters.
func (m *Manager) Get(path string) (File, bool) {
	if m == nil {
		return File{}, false
	}
	idx, ok := m.byPath[normalizeKey(path)]
	if !ok {
		return File{}, false
	}
	return m.files[idx], true
}

// Files returns a copy of all pinned files in canonical sorted order. Bytes
// are shared read-only snapshots; callers must not mutate them.
func (m *Manager) Files() []File {
	if m == nil {
		return nil
	}
	out := make([]File, len(m.files))
	copy(out, m.files)
	return out
}

// Fingerprint is the canonical digest of all pinned paths and raw contents.
func (m *Manager) Fingerprint() contract.Hash256 {
	if m == nil {
		return contract.Hash256{}
	}
	return m.fingerprint
}

// SemanticFingerprint is the identity-relevant digest: identical to
// Fingerprint except that volatile registration ID suffixes in
// EditorGenSymbol.json are normalized away.
func (m *Manager) SemanticFingerprint() contract.Hash256 {
	if m == nil {
		return contract.Hash256{}
	}
	return m.semanticFingerprint
}

func normalizeKey(path string) string {
	p := strings.ReplaceAll(filepath.ToSlash(strings.TrimSpace(path)), "\\", "/")
	p = strings.TrimPrefix(p, "./")
	return strings.ToLower(p)
}
