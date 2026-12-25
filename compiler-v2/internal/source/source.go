package source

import (
	"crypto/sha256"
	"encoding/hex"

	"craftland/compiler-v2/internal/diag"
)

// ID is the typed identity of a source file within one session.
// It is an index into a FileSet; the type prevents accidental mixing with
// other uint32 IDs (nodes, symbols, types).
type ID = diag.SourceRef

// File is an immutable snapshot of a source input.
//
// We read the content once and keep it here so every later stage (parse, diag
// rendering, caching) sees the exact same bytes. That "read once, share" rule
// avoids accidental drift and makes content hashing cheap and unambiguous.
type File struct {
	ID      ID
	Name    string // human-facing name/path as provided by the caller
	Content []byte // immutable; callers must not mutate

	// Hash is the SHA-256 of Content, hex-encoded.
	// It is computed at construction so cache keys and diagnostics can refer to
	// a stable identity without re-reading or re-hashing.
	Hash string
}

// NewFile builds an immutable File snapshot and computes its content hash.
// The content slice is copied so the caller cannot mutate the snapshot later.
func NewFile(id ID, name string, content []byte) File {
	copied := make([]byte, len(content))
	copy(copied, content)

	sum := sha256.Sum256(copied)

	return File{
		ID:      id,
		Name:    name,
		Content: copied,
		Hash:    hex.EncodeToString(sum[:]),
	}
}

// FileSet is an ordered, append-only collection of source snapshots.
// Order is part of determinism: iteration and ID assignment follow insertion
// order, so callers must add files in a stable (e.g. sorted-path) order.
type FileSet struct {
	files []File
}

// Add snapshots a file and returns its typed ID.
// The ID is the file's index; this keeps lookups O(1) and allocation-free.
func (fs *FileSet) Add(name string, content []byte) ID {
	id := ID(uint32(len(fs.files)))
	fs.files = append(fs.files, NewFile(id, name, content))
	return id
}

// Get returns the file for id. The boolean is false when id is out of range.
// Returning a copy of the small header is fine; Content stays shared/immutable.
func (fs *FileSet) Get(id ID) (File, bool) {
	i := int(id)
	if i < 0 || i >= len(fs.files) {
		return File{}, false
	}
	return fs.files[i], true
}

// Len reports how many files were snapshotted.
func (fs *FileSet) Len() int { return len(fs.files) }

// Files returns a copy of the slice header so callers can range safely without
// mutating the internal storage.
func (fs *FileSet) Files() []File {
	out := make([]File, len(fs.files))
	copy(out, fs.files)
	return out
}
