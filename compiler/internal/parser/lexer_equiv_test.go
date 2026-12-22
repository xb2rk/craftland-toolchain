package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"craftland/compiler/internal/parser/antlr"
	lex "craftland/compiler/internal/parser/lexer"
)

// antlrTokens enumerates the full ANTLR token stream (all channels,
// EOF last) for src.
func antlrTokens(src string) []HandToken {
	lx := lex.NewFCGLexer(antlr.NewInputStream(src))
	var out []HandToken
	for {
		tok := lx.NextToken()
		if tok == nil {
			break
		}
		out = append(out, HandToken{
			Type:    tok.GetTokenType(),
			Text:    tok.GetText(),
			Channel: tok.GetChannel(),
			Line:    tok.GetLine(),
			Col:     tok.GetColumn(),
		})
		if tok.GetTokenType() == antlr.TokenEOF {
			break
		}
	}
	return out
}

func compareTokenStreams(path, src string) string {
	hand, _ := LexHand(src)
	want := antlrTokens(src)
	n := len(hand)
	if len(want) > n {
		n = len(want)
	}
	for i := 0; i < n; i++ {
		if i >= len(hand) {
			return fmt.Sprintf("%s: hand stream ended at %d, ANTLR has %+v", path, i, want[i])
		}
		if i >= len(want) {
			return fmt.Sprintf("%s: ANTLR stream ended at %d, hand has %+v", path, i, hand[i])
		}
		if hand[i] != want[i] {
			return fmt.Sprintf("%s: token %d mismatch\n hand : %+v\n antlr: %+v\n src@tok: %q", path, i, hand[i], want[i], snippet(src, hand[i].Line, hand[i].Col))
		}
	}
	return ""
}

func snippet(src string, line, col int) string {
	lines := strings.Split(src, "\n")
	if line-1 < 0 || line-1 >= len(lines) {
		return ""
	}
	text := lines[line-1]
	if col > len(text) {
		col = len(text)
	}
	lo := col - 20
	if lo < 0 {
		lo = 0
	}
	hi := col + 30
	if hi > len(text) {
		hi = len(text)
	}
	return text[lo:hi]
}

func collectSources(t *testing.T, roots []string) []string {
	t.Helper()
	var files []string
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			switch strings.ToLower(filepath.Ext(path)) {
			case ".fcg", ".fcc":
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	sort.Strings(files)
	return files
}

// TestHandLexerMatchesANTLR compares the hand lexer token stream with
// the ANTLR lexer over in-repo fixtures, and additionally over real
// project Assets when FC_EQUIV_PROJECTS_ROOT points at a directory of
// project checkouts (D:\Craftland Projects locally).
func TestHandLexerMatchesANTLR(t *testing.T) {
	roots := []string{filepath.Join("..", "..", "testdata", "fixtures")}
	if projRoot := os.Getenv("FC_EQUIV_PROJECTS_ROOT"); projRoot != "" {
		names := map[string]bool{}
		for _, n := range strings.Split(os.Getenv("FC_EQUIV_PROJECTS"), ",") {
			if n = strings.TrimSpace(n); n != "" {
				names[n] = true
			}
		}
		entries, err := os.ReadDir(projRoot)
		if err != nil {
			t.Fatalf("FC_EQUIV_PROJECTS_ROOT: %v", err)
		}
		for _, e := range entries {
			if !e.IsDir() || (len(names) > 0 && !names[e.Name()]) {
				continue
			}
			assets := filepath.Join(projRoot, e.Name(), "Assets")
			if st, err := os.Stat(assets); err == nil && st.IsDir() {
				roots = append(roots, assets)
			}
		}
	}
	files := collectSources(t, roots)
	if len(files) == 0 {
		t.Skip("no sources collected")
	}
	var failures []string
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if msg := compareTokenStreams(f, string(data)); msg != "" {
			failures = append(failures, msg)
			if len(failures) >= 10 {
				break
			}
		}
	}
	if len(failures) > 0 {
		t.Fatalf("%d+ files mismatch (showing first %d):\n%s", len(failures), len(failures), strings.Join(failures, "\n---\n"))
	}
	t.Logf("token streams equal on %d files", len(files))
}
