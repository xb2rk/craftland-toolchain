package parser

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/source"
)

// TestASTGolden compares this parser's full AST (indented JSON,
// spans included) against goldens produced by the FROZEN V3
// parser (V3 — snapshot archived/ at tag v1.0.0) under ast_golden/. Acceptance
// (zero diagnostics, TestCorpusDifferential) proves the same
// files are accepted; this proves the same tree is built — the
// V3 parser is itself the port of V1's hand parser, which V1
// differential-tested against ANTLR, so ours == V3 closes the
// chain ours == V1-hand == ANTLR on this corpus.
//
// Regeneration: re-run the scratch generator (a verbatim copy of
// the V3 snapshot (archived/ at tag v1.0.0) internal/{contract,source,frontend} in a
// temp module retaining the craftland/compiler-v3 module name,
// main parses each fixture file with FileID 1 / Path=relkey and
// writes MarshalIndent goldens). A mismatch is a parser bug to
// fix here — never edit a golden to match, unless the divergence
// is a deliberate, recorded behavior change (then regenerate and
// say so in the commit).
func TestASTGolden(t *testing.T) {
	fixtureRoot := filepath.Join("..", "..", "..", "testdata", "corpus_v1", "frontend-lexer-parser")
	goldenRoot := filepath.Join(fixtureRoot, "ast_golden")
	checked := 0
	for _, sub := range []string{"corpus", "valid"} {
		root := filepath.Join(fixtureRoot, sub)
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if ext != ".fcg" && ext != ".fcc" {
				return nil
			}
			rel, err := filepath.Rel(fixtureRoot, path)
			if err != nil {
				return err
			}
			key := filepath.ToSlash(rel)
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			goldenPath := filepath.Join(goldenRoot, filepath.FromSlash(key)+".json")
			want, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("%s: read golden: %v (regenerate with the V3 scratch generator)", key, err)
			}
			bag := &contract.Bag{}
			f := ParseFile(source.File{ID: 1, Path: key, Bytes: b}, bag)
			if f == nil {
				t.Fatalf("%s: nil file", key)
			}
			if bag.HasErrors() {
				t.Fatalf("%s: unexpected diagnostics: %+v", key, bag.Items())
			}
			got, err := json.MarshalIndent(f, "", "  ")
			if err != nil {
				t.Fatalf("%s: marshal: %v", key, err)
			}
			got = append(got, '\n')
			if !bytes.Equal(got, want) {
				t.Fatalf("%s: AST diverges from frozen V3 golden\n%s", key, firstDiff(got, want))
			}
			checked++
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	if checked == 0 {
		t.Fatalf("no goldens compared (fixture missing?)")
	}
	t.Logf("ast goldens compared: %d", checked)
}

func firstDiff(got, want []byte) string {
	n := len(got)
	if len(want) < n {
		n = len(want)
	}
	i := 0
	for i < n && got[i] == want[i] {
		i++
	}
	lo := i - 120
	if lo < 0 {
		lo = 0
	}
	return fmt.Sprintf("first diff at byte %d (got %d bytes, want %d)\n got: %q\nwant: %q",
		i, len(got), len(want),
		string(got[lo:min(len(got), i+200)]),
		string(want[lo:min(len(want), i+200)]))
}
