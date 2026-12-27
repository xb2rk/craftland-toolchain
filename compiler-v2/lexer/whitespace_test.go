package lexer

import "testing"

func TestSpaceNewlinePredicates(t *testing.T) {
	for _, c := range []byte{' ', '\t'} {
		if !isSpaceByte(c) {
			t.Errorf("isSpaceByte(%q) = false, want true", c)
		}
	}
	for _, c := range []byte{'\n', '\r', 'a', 0} {
		if isSpaceByte(c) {
			t.Errorf("isSpaceByte(%q) = true, want false", c)
		}
	}
	for _, c := range []byte{'\n', '\r'} {
		if !isNewlineByte(c) {
			t.Errorf("isNewlineByte(%q) = false, want true", c)
		}
	}
	for _, c := range []byte{' ', '\t', 'a', 0} {
		if isNewlineByte(c) {
			t.Errorf("isNewlineByte(%q) = true, want false", c)
		}
	}
}

// Line counting follows V1/ANTLR parity (compiler lexer_hand advance):
// only '\n' advances the line, so CRLF is one break and a lone '\r'
// is newline-classified whitespace without a line increment.
func TestLexerCRLFLineCounting(t *testing.T) {
	toks, diags := lex(t, "var a int = 1\r\nvar b int = 2\rvar c int = 3\n")
	if len(diags) != 0 {
		t.Fatalf("unexpected diags: %+v", diags)
	}
	lines := map[string]uint32{}
	for _, tok := range toks {
		if _, seen := lines[tok.Text]; !seen {
			lines[tok.Text] = tok.Line
		}
	}
	if lines["b"] != 2 {
		t.Fatalf("token b line = %d, want 2 after CRLF", lines["b"])
	}
	if lines["c"] != 2 {
		t.Fatalf("token c line = %d, want 2 after lone CR (no line increment)", lines["c"])
	}
}
