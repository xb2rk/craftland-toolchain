// Package source is the single-read data plane for one compile.
//
// Every project source and EditorGen file is read from disk exactly
// once; digests are computed from the bytes held in memory, and all
// later stages consume those bytes instead of re-reading files. A
// Manager is immutable after Load: because the caller holds the
// per-project lock for the whole compile, the bytes cannot drift
// underneath it — that invariant is what makes re-verification reads
// unnecessary downstream.
package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// File is one loaded input file. Digest is the SHA-256 hex of Bytes
// exactly as read. Path is slash-normalized and relative to its root.
type File struct {
	Path    string
	Bytes   []byte
	Digest  string
	Size    int64
	ModTime time.Time
}

// Manager owns every input file's bytes for one compile.
type Manager struct {
	assets  map[string]*File
	editor  map[string]*File
	ordered []*File
	egenOrd []*File
}

// IsSourcePath reports whether p is a compilable project source. It
// is the single inclusion rule shared by Load and StatFingerprintDirs
// so a stat-only fingerprint describes exactly the set Load reads.
func IsSourcePath(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".fcg", ".fcc", ".fcgt":
		return true
	}
	return false
}

// Load reads every compilable assets file and every EditorGen file
// exactly once. Assets inclusion is by extension; EditorGen inclusion
// is all regular files because snapshot pairing depends on the set.
func Load(ctx context.Context, assetsDir, editorGenDir string) (*Manager, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := os.Stat(assetsDir); err != nil {
		return nil, fmt.Errorf("source: assets dir: %w", err)
	}
	if _, err := os.Stat(editorGenDir); err != nil {
		return nil, fmt.Errorf("source: editorGen dir: %w", err)
	}
	assets, ordered, err := loadTree(ctx, assetsDir, IsSourcePath)
	if err != nil {
		return nil, fmt.Errorf("source: assets: %w", err)
	}
	editor, egenOrd, err := loadTree(ctx, editorGenDir, func(string) bool { return true })
	if err != nil {
		return nil, fmt.Errorf("source: editorGen: %w", err)
	}
	return &Manager{assets: assets, editor: editor, ordered: ordered, egenOrd: egenOrd}, nil
}

func loadTree(ctx context.Context, root string, include func(rel string) bool) (map[string]*File, []*File, error) {
	byPath := map[string]*File{}
	var ordered []*File
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !include(rel) {
			return nil
		}
		// The one and only read of this file for the compile. Digest
		// is computed from these bytes, so no later stage needs disk.
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		f := &File{Path: rel, Bytes: data, Digest: hex.EncodeToString(sum[:]), Size: int64(len(data)), ModTime: info.ModTime()}
		byPath[rel] = f
		ordered = append(ordered, f)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Path < ordered[j].Path })
	return byPath, ordered, nil
}

// Get returns an assets file by slash-normalized relative path.
func (m *Manager) Get(path string) (*File, bool) {
	if m == nil {
		return nil, false
	}
	f, ok := m.assets[path]
	return f, ok
}

// GetEditorGen returns an EditorGen file by relative slash path.
func (m *Manager) GetEditorGen(path string) (*File, bool) {
	if m == nil {
		return nil, false
	}
	f, ok := m.editor[path]
	return f, ok
}

// AssetsFiles returns loaded assets files sorted by path.
func (m *Manager) AssetsFiles() []*File {
	if m == nil {
		return nil
	}
	return append([]*File(nil), m.ordered...)
}

// EditorGenFiles returns loaded EditorGen files sorted by path.
func (m *Manager) EditorGenFiles() []*File {
	if m == nil {
		return nil
	}
	return append([]*File(nil), m.egenOrd...)
}

type statEntry struct {
	path string
	size int64
	mod  int64
}

func writeFingerprintScope(sb *strings.Builder, scope string, entries []statEntry) {
	sort.Slice(entries, func(i, j int) bool { return entries[i].path < entries[j].path })
	for _, e := range entries {
		fmt.Fprintf(sb, "%s\x00%s\x00%d\x00%d\n", scope, e.path, e.size, e.mod)
	}
}

// StatFingerprint is a cheap identity over the loaded set (paths,
// sizes, mtimes — no content hashing). It answers "probably
// unchanged since the last full load" for the fast cache path; a
// same-size same-mtime edit is the documented residual risk there,
// never acceptable on the full-load path which hashes content.
func (m *Manager) StatFingerprint() string {
	if m == nil {
		return ""
	}
	var sb strings.Builder
	assets := make([]statEntry, 0, len(m.ordered))
	for _, f := range m.ordered {
		assets = append(assets, statEntry{f.Path, f.Size, f.ModTime.UnixNano()})
	}
	writeFingerprintScope(&sb, "assets", assets)
	editor := make([]statEntry, 0, len(m.egenOrd))
	for _, f := range m.egenOrd {
		editor = append(editor, statEntry{f.Path, f.Size, f.ModTime.UnixNano()})
	}
	writeFingerprintScope(&sb, "editor", editor)
	sum := sha256.Sum256([]byte(sb.String()))
	return hex.EncodeToString(sum[:])
}

// StatFingerprintDirs computes the same fingerprint from stats alone,
// without reading content. Inclusion and formatting are shared with
// Load so the two agree on an unchanged tree (pinned by test).
func StatFingerprintDirs(ctx context.Context, assetsDir, editorGenDir string) (string, error) {
	var sb strings.Builder
	for _, tree := range []struct {
		root    string
		scope   string
		include func(string) bool
	}{
		{assetsDir, "assets", IsSourcePath},
		{editorGenDir, "editor", func(string) bool { return true }},
	} {
		var entries []statEntry
		err := filepath.WalkDir(tree.root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(tree.root, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if !tree.include(rel) {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			entries = append(entries, statEntry{rel, info.Size(), info.ModTime().UnixNano()})
			return nil
		})
		if err != nil {
			return "", fmt.Errorf("source: fingerprint %s: %w", tree.scope, err)
		}
		writeFingerprintScope(&sb, tree.scope, entries)
	}
	sum := sha256.Sum256([]byte(sb.String()))
	return hex.EncodeToString(sum[:]), nil
}
