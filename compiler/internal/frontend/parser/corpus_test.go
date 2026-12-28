package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/source"
)

// TestCorpusDifferential parses every .fcg/.fcc under FC_CORPUS_ROOTS
// (os path-list separator) and reports clean vs diagnostic counts.
// Stock-accepted corpus files must parse with zero diagnostics.
// Skipped when the env var is unset.
func TestCorpusDifferential(t *testing.T) {
	roots := os.Getenv("FC_CORPUS_ROOTS")
	if roots == "" {
		t.Skip("FC_CORPUS_ROOTS not set")
	}
	var files []string
	for _, root := range filepath.SplitList(roots) {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if ext == ".fcg" || ext == ".fcc" {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	var failures []string
	clean := 0
	for i, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		bag := &contract.Bag{}
		f := ParseFile(source.File{ID: contract.FileID(i + 1), Path: path, Bytes: b}, bag)
		if f == nil {
			failures = append(failures, filepath.Base(path)+":nil")
			continue
		}
		if !bag.HasErrors() {
			clean++
			continue
		}
		d := bag.Items()[0]
		failures = append(failures, filepath.Base(path))
		t.Logf("FAIL %s:%d:%d %s (%d diags total)", path, d.Span.StartLine, d.Span.StartCol, d.Message, len(bag.Items()))
	}
	t.Logf("corpus: %d/%d clean, %d with diagnostics", clean, len(files), len(files)-clean)
	if len(failures) > 0 {
		t.Fatalf("%d corpus files have diagnostics (first: %s)", len(failures), failures[0])
	}
}
