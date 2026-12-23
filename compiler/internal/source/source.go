// Package source is the single-read data plane for one compile: every
// project source and EditorGen file is read from disk exactly once, its
// digest is computed from the bytes held in memory, and all later stages
// (snapshot identity, indexing, EditorGen pairing) consume those bytes
// instead of re-reading files. This replaces the previous flow in which
// the same file was read and hashed two or three times per compile
// (scanFiles, then indexSourceFile, then a fallback re-read in emit).
//
// A Manager is immutable after Load. Because the wrapper already holds
// the per-project lock for the whole compile, the bytes in a Manager
// cannot drift underneath a compile that consumes them; that invariant
// is what allows later stages to skip re-verification reads.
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

// File is one loaded input file. Digest is the SHA-256 hex of Bytes as
// read from disk (raw, un-normalized). Path is slash-normalized and
// relative to its root (assets or EditorGen), never absolute.
type File struct {
	Path    string
	Bytes   []byte
	Digest  string
	Size    int64
	ModTime time.Time
}

// Manager owns the bytes of every input file for one compile.
type Manager struct {
	assets  map[string]*File
	editor  map[string]*File
	ordered []*File // assets files, sorted by Path
	egenOrd []*File // EditorGen files, sorted by Path
}

// IsSourcePath reports whether p is a compilable project source. It is
// the single inclusion rule shared by Load and StatFingerprintDirs so a
// stat-only fingerprint always describes exactly the set Load would read.
func IsSourcePath(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".fcg", ".fcc", ".fcgt":
		return true
	}
	return false
}

// Load reads every compilable assets file and every EditorGen file
// exactly once. Assets inclusion is by extension (IsSourcePath);
// EditorGen inclusion is "all regular files" because the editor snapshot
// pairing depends on the exact file set.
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
		// The one and only read of this file for the compile. Digest and
		// ModTime are captured from the same open/stat pass so no later
		// stage ever needs to touch the file again.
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

// Get returns the assets file at a slash-normalized relative path.
func (m *Manager) Get(path string) (*File, bool) {
	if m == nil {
		return nil, false
	}
	f, ok := m.assets[path]
	return f, ok
}

// GetEditorGen returns the EditorGen file with the given base-relative
// slash path (libraries live flat in the EditorGen directory).
func (m *Manager) GetEditorGen(path string) (*File, bool) {
	if m == nil {
		return nil, false
	}
	f, ok := m.editor[path]
	return f, ok
}

// AssetsFiles returns the loaded assets files sorted by path.
func (m *Manager) AssetsFiles() []*File {
	if m == nil {
		return nil
	}
	return append([]*File(nil), m.ordered...)
}

// EditorGenFiles returns the loaded EditorGen files sorted by path.
func (m *Manager) EditorGenFiles() []*File {
	if m == nil {
		return nil
	}
	return append([]*File(nil), m.egenOrd...)
}

// StatFingerprint is a cheap identity over the loaded set: paths, sizes
// and mtimes only, no content hashing. It is deliberately NOT a content
// digest — it answers "probably unchanged since the last full load" for
// the fast L3 path, where a full semantic check happens only on miss.
func (m *Manager) StatFingerprint() string {
	if m == nil {
		return ""
	}
	var b strings.Builder
	for _, f := range m.ordered {
		fmt.Fprintf(&b, "assets\x00%s\x00%d\x00%d\n", f.Path, f.Size, f.ModTime.UnixNano())
	}
	for _, f := range m.egenOrd {
		fmt.Fprintf(&b, "editor\x00%s\x00%d\x00%d\n", f.Path, f.Size, f.ModTime.UnixNano())
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// StatFingerprintDirs computes the same fingerprint from directory stats
// alone, without reading any file bytes. Inclusion rules and formatting
// are shared with Load/StatFingerprint so the two always agree on an
// unchanged tree (pinned by test).
func StatFingerprintDirs(ctx context.Context, assetsDir, editorGenDir string) (string, error) {
	var b strings.Builder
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
			entries = append(entries, statEntry{path: rel, size: info.Size(), mod: info.ModTime().UnixNano()})
			return nil
		})
		if err != nil {
			return "", fmt.Errorf("source: fingerprint %s: %w", tree.scope, err)
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].path < entries[j].path })
		for _, e := range entries {
			fmt.Fprintf(&b, "%s\x00%s\x00%d\x00%d\n", tree.scope, e.path, e.size, e.mod)
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:]), nil
}

type statEntry struct {
	path string
	size int64
	mod  int64
}
