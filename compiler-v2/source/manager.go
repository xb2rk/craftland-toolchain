package source

import (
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

// SourceKind distinguishes project assets from generated EditorGen files.
type SourceKind uint8

const (
	KindAsset SourceKind = iota + 1
	KindEditorGen
)

// File is one immutable source snapshot with its content digest.
type File struct {
	Path   string
	Kind   SourceKind
	Bytes  []byte
	Digest contract.Hash256
}

// Options describes the roots to load. Paths are adapter-supplied; this
// package reads no environment variables.
type Options struct {
	AssetsDir    string
	EditorGenDir string
	Workers      int
}

type target struct {
	abs  string
	rel  string
	kind SourceKind
}

// Manager holds the pinned bytes of one project snapshot.
type Manager struct {
	files       []File
	byPath      map[string]int
	fingerprint contract.Hash256
}

type fileReader func(string) ([]byte, error)

// Load reads every file under AssetsDir and EditorGenDir exactly once.
func Load(ctx context.Context, opts Options) (*Manager, error) {
	return load(ctx, opts, os.ReadFile)
}

func load(ctx context.Context, opts Options, read fileReader) (*Manager, error) {
	if opts.Workers < 1 {
		opts.Workers = 1
	}
	var targets []target
	for _, root := range []struct {
		dir  string
		kind SourceKind
	}{{opts.AssetsDir, KindAsset}, {opts.EditorGenDir, KindEditorGen}} {
		if root.dir == "" {
			continue
		}
		found, err := discover(root.dir, root.kind)
		if err != nil {
			return nil, err
		}
		targets = append(targets, found...)
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].kind != targets[j].kind {
			return targets[i].kind < targets[j].kind
		}
		return targets[i].rel < targets[j].rel
	})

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
					return
				}
				t := targets[idx]
				data, err := read(t.abs)
				if err != nil {
					errCh <- fmt.Errorf("source: read %s: %w", t.rel, err)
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

	m := &Manager{files: slots, byPath: make(map[string]int, len(slots))}
	h := sha256.New()
	for i, f := range slots {
		key := normalizeKey(f.Path)
		if _, exists := m.byPath[key]; !exists {
			m.byPath[key] = i
		}
		var prefix [5]byte
		prefix[0] = byte(f.Kind)
		binary.BigEndian.PutUint32(prefix[1:], uint32(len(f.Path)))
		_, _ = h.Write(prefix[:])
		_, _ = h.Write([]byte(f.Path))
		_, _ = h.Write(f.Digest[:])
	}
	copy(m.fingerprint[:], h.Sum(nil))
	return m, nil
}

func discover(root string, kind SourceKind) ([]target, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("source: %s is not a directory", root)
	}
	var out []target
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if strings.EqualFold(d.Name(), "StringCollection.json") ||
			strings.HasPrefix(d.Name(), ".cache-") || strings.HasPrefix(d.Name(), ".parse-") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out = append(out, target{abs: path, rel: filepath.ToSlash(rel), kind: kind})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("source: walk %s: %w", root, err)
	}
	return out, nil
}

// Get returns the pinned file for a project-relative path, using Windows
// case-insensitive and separator-insensitive matching.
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

// Files returns a copy of all pinned files in canonical sorted order.
func (m *Manager) Files() []File {
	if m == nil {
		return nil
	}
	out := make([]File, len(m.files))
	copy(out, m.files)
	return out
}

// Fingerprint is the canonical digest of all pinned paths and contents.
func (m *Manager) Fingerprint() contract.Hash256 {
	if m == nil {
		return contract.Hash256{}
	}
	return m.fingerprint
}

func normalizeKey(path string) string {
	p := strings.ReplaceAll(filepath.ToSlash(strings.TrimSpace(path)), "\\", "/")
	p = strings.TrimPrefix(p, "./")
	return strings.ToLower(p)
}
