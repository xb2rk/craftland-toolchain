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

// lexerProbes returns systematic probe inputs for differential lexer
// testing: numeric literal families, escapes outside strings, string
// and rune forms, color literals, identifier/keyword edges and
// operator clusters. Each probe is checked bare and in MODE1 contexts
// (after an identifier), which is where the guessed patterns from the
// reconstructed grammar (lost characters in .g4 text) can diverge.
func lexerProbes() []string {
	var probes []string
	add := func(s string) { probes = append(probes, s) }
	intHeads := []string{"0", "1", "9", "12", "1_2", "0x", "0X", "0b", "0B", "0o", "0O", "0x1F", "0b101", "0o777", "1__2", "0x_1", "0b_1", "00", "09", "0_1", "123", "0xFF", "5"}
	intTails := []string{"", "_", "i", "a", "e5", ".5", "p3", "_5", "__5"}
	for _, h := range intHeads {
		for _, tt := range intTails {
			add(h + tt)
		}
	}
	for _, f := range []string{
		"1.5", "1.", ".5", "1e5", "1E+5", "1.5e-2", "1e", "1e+", "1_0.5", "1.5_",
		"1_.5", "1._5", ".e5", "1.e5", "0x1p3", "0x1.8p1", "0x.8p1", "0x1p", "0x1.8",
		"0x1P-2", "0X1p3", "1.5i", "2i", ".5i", "1i", "0x1p3i", "1_000", "1_000.5", "0b1.1",
	} {
		add(f)
	}
	for _, e := range []string{`\x41`, `\x`, `\x4G`, `\101`, `\1`, `\8`, `\u1234`, `\U0001F600`, `\u12`, `\q`, `\\`, `\0`, `\77`, `\7778`} {
		add(e)
	}
	for _, s := range []string{`"abc"`, `"a\nb"`, `"abc`, "`raw`", "``", "`a", "'a'", `'\n'`, "''", "'ab'", "\"a\nb\"", `'\''`, "'a\nb'"} {
		add(s)
	}
	for _, c := range []string{"#FF0000", "#FFF", "#FF 00", "#FF00AA BB", "#", "#G", "#FF00AA ", "#12345678", "#1", "#12 34 56", "#FF_FF", "#F_F", "#FF__00", "#FF_0", "#_FF"} {
		add(c)
	}
	for _, id := range []string{"define", "defineX", "define1", "Type", "type", "thisEntity", "thisentity", "int64", "int64x", "Color", "color", "Vector2", "Vector20", "nil", "truex", "_x", "x_1", "ηx", "λ"} {
		add(id)
	}
	for _, op := range []string{"++", "+", "+=", "<<=", ">>=", ">>", ">>>", "<=", "&&&", "===", "!==", "->", "...", ":=", "::", "<<", "<", "<=>", "!~"} {
		add(op)
	}
	return probes
}

// TestHandLexerDifferentialProbing compares hand vs ANTLR token
// streams on systematic probe inputs, bare and in MODE1 contexts.
func TestHandLexerDifferentialProbing(t *testing.T) {
	var failures []string
	check := func(src string) {
		if msg := compareTokenStreams("probe", src); msg != "" {
			failures = append(failures, fmt.Sprintf("src=%q\n%s", src, msg))
		}
	}
	for _, p := range lexerProbes() {
		check(p)
		check("w " + p + " w")
		check("w\n" + p)
		check("w; " + p)
		check("w /*c*/\n" + p)
		check("w /*c\n*/ " + p)
		if len(failures) >= 20 {
			break
		}
	}
	if len(failures) > 0 {
		t.Fatalf("%d+ probe mismatches:\n%s", len(failures), strings.Join(failures, "\n---\n"))
	}
}
