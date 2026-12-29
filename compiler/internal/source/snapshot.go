package source

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"

	"craftland/compiler/internal/contract"
)

// File is one source file read exactly once.
type File struct {
	ID     contract.FileID
	Path   string // normalized slash-clean path
	Digest contract.Digest
	Bytes  []byte
}

// Snapshot is an immutable compile input snapshot. IDs are
// assigned 1..n in sorted-path order, so the same input set
// always yields the same IDs regardless of argument order.
//
// Phase 10.2: Snapshot was kept (owner decision) but trimmed to
// the surface production actually uses — ReadSnapshot + Files.
// The previous Len/File/ByPath/Digest accessors had no callers
// outside this package's tests and were deleted; per-file
// digests remain on File, and set digests are DigestFiles.
type Snapshot struct {
	files []File
}

// Files returns a deep copy of files in deterministic order: the
// returned File values (including Bytes) are caller-owned, so
// mutating them cannot reach the snapshot (immutable input
// contract).
func (s *Snapshot) Files() []File {
	if s == nil {
		return nil
	}
	out := make([]File, len(s.files))
	for i, f := range s.files {
		out[i] = File{ID: f.ID, Path: f.Path, Digest: f.Digest, Bytes: append([]byte(nil), f.Bytes...)}
	}
	return out
}

// DigestFiles hashes a file set independent of slice order:
// sorted paths with per-file digests (computed from bytes when
// the loader left Digest zero). This is the one owner of the
// project-snapshot digest (Phase 9.4; previously session's
// private snapshotDigest): session's L3 cache key and backend's
// BundleIdentity both consume it via Generation.IdentityParts.
func DigestFiles(files []File) string {
	sorted := append([]File(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	h := sha256.New()
	for _, f := range sorted {
		d := f.Digest
		if d.IsZero() {
			d = sha256.Sum256(f.Bytes)
		}
		fmt.Fprintf(h, "%s\x00%x\x00", f.Path, d)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// NormalizePath normalizes a source path into a stable
// slash-clean form: backslashes become slashes, the path is
// cleaned against a virtual root (so ".." cannot escape), and
// leading slashes/dots are dropped. "." normalizes to "".
func NormalizePath(p string) string {
	p = path.Clean("/" + filepathToSlash(p))
	for len(p) > 0 && p[0] == '/' {
		p = p[1:]
	}
	if p == "." {
		return ""
	}
	return p
}

func filepathToSlash(p string) string {
	b := []byte(p)
	for i := range b {
		if b[i] == '\\' {
			b[i] = '/'
		}
	}
	return string(b)
}

// ReadSnapshot reads each path exactly once from fsys and
// returns an immutable snapshot. Paths are normalized and
// sorted deterministically; duplicate normalized paths are an
// error (two spellings of one file must not become two files).
// Errors are returned as Go errors; session converts them to
// diagnostics at its boundary — this package does no reporting
// of its own.
func ReadSnapshot(fsys fs.FS, paths []string) (*Snapshot, error) {
	if fsys == nil {
		return nil, fmt.Errorf("source: nil fs")
	}
	normalized := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		n := NormalizePath(p)
		if n == "" {
			return nil, fmt.Errorf("source: empty path")
		}
		if _, ok := seen[n]; ok {
			return nil, fmt.Errorf("source: duplicate path %q", n)
		}
		seen[n] = struct{}{}
		normalized = append(normalized, n)
	}
	slices.Sort(normalized)

	files := make([]File, 0, len(normalized))
	for i, p := range normalized {
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, fmt.Errorf("source: read %s: %w", p, err)
		}
		id := contract.FileID(i + 1)
		files = append(files, File{ID: id, Path: p, Digest: contract.SumSHA256(b), Bytes: append([]byte(nil), b...)})
	}
	return &Snapshot{files: files}, nil
}
