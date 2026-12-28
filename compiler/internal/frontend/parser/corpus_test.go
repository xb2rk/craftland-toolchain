package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/source"
)

// TestCorpusDifferential parses every .fcg/.fcc file under the
// frontend-lexer-parser corpus fixture (a snapshot of the frozen
// V1 corpus, absolute paths cleaned) and requires zero
// diagnostics: every corpus file is stock-accepted, so the parser
// must accept it cleanly. This runs unconditionally — file-on-disk
// coverage is the breadth net under the inline unit tests, which
// keep the fine-grained assertions (precedence shapes, recovery
// diagnostic counts) that files alone cannot express.
func TestCorpusDifferential(t *testing.T) {
	// package dir: internal/frontend/parser -> compiler root is ../../..
	root := filepath.Join("..", "..", "..", "testdata", "corpus_v1", "frontend-lexer-parser", "corpus")
	var files []string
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
		t.Fatalf("walk corpus %s: %v", root, err)
	}
	if len(files) == 0 {
		t.Fatalf("no corpus files found under %s (fixture missing?)", root)
	}
	var failures []string
	for i, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		bag := &contract.Bag{}
		f := ParseFile(source.File{ID: contract.FileID(i + 1), Path: path, Bytes: b}, bag)
		if f == nil {
			failures = append(failures, path+":nil-file")
			continue
		}
		if bag.HasErrors() {
			d := bag.Items()[0]
			failures = append(failures, path)
			t.Logf("FAIL %s:%d:%d %s (%d diags total)", path, d.Span.StartLine, d.Span.StartCol, d.Message, len(bag.Items()))
		}
	}
	if len(failures) > 0 {
		t.Fatalf("%d/%d corpus files have diagnostics (first: %s)", len(failures), len(files), failures[0])
	}
	t.Logf("corpus: %d/%d files clean", len(files), len(files))
}
