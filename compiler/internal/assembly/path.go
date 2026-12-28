package assembly

import (
	"encoding/base64"
	"fmt"
	"path/filepath"
	"strings"

	"craftland/compiler/internal/toolchain"
)

// DisplayPath is the single canonical display spelling of a
// source-relative path (V1 bind/graph.go displayPath, audit
// 15.34): "./" + file when file already starts with "Assets/",
// else "./Assets/" + file. Every artifact spelling (graph IDs,
// OriginalScriptPath, position strings, manifest values) goes
// through this function; V3's unconditional ./Assets prefix was
// the drift.
func DisplayPath(path string) string {
	if strings.HasPrefix(path, "Assets/") {
		return "./" + path
	}
	return "./Assets/" + path
}

// DisplayPathFunc returns DisplayPath as an emit.Deps seam func.
func DisplayPathFunc() func(string) string { return DisplayPath }

// SourceKeyFromDisplay inverts DisplayPath (V1 emit/files.go):
// backslashes fold to slashes, one leading "./" and one leading
// "Assets/" strip.
func SourceKeyFromDisplay(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "Assets/")
	return p
}

// BlobSourcePath decodes a blob/graph name back to its display
// path (V1 generation/manifest.go BlobSourcePath): the name is
// base64(prefix || displayPath) with an optional .fccb suffix.
func BlobSourcePath(name string) string {
	s := strings.TrimSuffix(name, ".fccb")
	for len(s)%4 != 0 {
		s += "="
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return ""
	}
	source := string(b)
	if i := strings.Index(source, "./"); i >= 0 {
		return source[i:]
	}
	return source
}

// BlobID computes the editor blob/graph name for a source path:
// base64(prefix || displayPath), fail-closed exactly as V1
// loader/editor.go BlobID (local path, no backslash, and the
// result must be a single local path segment that round-trips).
func BlobID(prefix []byte, path string) (string, error) {
	if !filepath.IsLocal(path) || strings.Contains(path, "\\") || path == "." {
		return "", fmt.Errorf("assembly: non-local source path %q", path)
	}
	id := base64.StdEncoding.EncodeToString(append(append([]byte(nil), prefix...), DisplayPath(path)...))
	if filepath.Base(id) != id || !filepath.IsLocal(id) || BlobSourcePath(id) != DisplayPath(path) {
		return "", fmt.Errorf("assembly: unrepresentable graph ID for %q", path)
	}
	return id, nil
}

// EditorBlobID is BlobID with the snapshot's prefix. A nil
// editor fails closed: production naming never guesses.
func EditorBlobID(ed *toolchain.EditorSnapshot, path string) (string, error) {
	if ed == nil {
		return "", fmt.Errorf("assembly: graph ID for %q needs an editor snapshot", path)
	}
	return BlobID(ed.Prefix, path)
}

// GraphID returns the graph's registration ID: the editor
// BlobID when a snapshot is present, else the synthetic
// own:// registration derived from the display path (V1
// bind/graph.go CandidateGraphID). The synthetic form is the
// hermetic-generation spelling; production generations carry
// an editor snapshot and always take the BlobID branch.
func GraphID(ed *toolchain.EditorSnapshot, path string) (string, error) {
	if ed != nil {
		return EditorBlobID(ed, path)
	}
	return "own://" + DisplayPath(path), nil
}

// GraphIDFunc returns GraphID as an emit.Deps seam func. An
// unrepresentable path yields "" so emit diagnoses the missing
// ID instead of emitting a guessed registration.
func GraphIDFunc(ed *toolchain.EditorSnapshot) func(string) string {
	return func(path string) string {
		id, err := GraphID(ed, path)
		if err != nil {
			return ""
		}
		return id
	}
}
