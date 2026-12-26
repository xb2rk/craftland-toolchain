package lexer

import (
	"strings"
	"testing"

	"craftland/compiler-v2/contract"
)

func kinds(toks []Token) []TokenKind {
	out := make([]TokenKind, 0, len(toks))
	for _, tok := range toks {
		out = append(out, tok.Kind)
	}
	return out
}

func hasNLSEMI(toks []Token) bool {
	for _, t := range toks {
		if t.Kind == TokNLSEMI {
			return true
		}
	}
	return false
}

func TestLexerNLSEMIInsertAndSuppress(t *testing.T) {
	src := "var a int = 1\nvar b int = a +\n  2\n"
	toks, diags := Lex([]byte(src), 1)
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", diags)
	}
	if !hasNLSEMI(toks) {
		t.Fatal("NLSEMI not inserted between statements")
	}
	for i, tok := range toks {
		if tok.Kind == TokNLSEMI && i > 0 && toks[i-1].Kind == TokPlus {
			t.Fatal("NLSEMI inserted after binary operator (continuation line)")
		}
		if tok.Kind == TokNLSEMI && !tok.Virtual {
			t.Fatal("NLSEMI token must be virtual")
		}
	}
}

func TestLexerMultilineStringAndComments(t *testing.T) {
	src := "// lead\nvar s string = \"line1\nline2\" /* block\ncomment */\nvar c Color = #AABBCCDD\n"
	toks, diags := Lex([]byte(src), 1)
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", diags)
	}
	var str, color string
	for _, tok := range toks {
		if tok.Kind == TokString {
			str = tok.Text
		}
		if tok.Kind == TokColor {
			color = tok.Text
		}
	}
	if str != "line1\nline2" || color != "#AABBCCDD" {
		t.Fatalf("string=%q color=%q", str, color)
	}
}

func TestLexerByteSpansAndLineCol(t *testing.T) {
	src := "graph A {}\nvar x = 42\n"
	toks, diags := Lex([]byte(src), 7)
	if len(diags) != 0 {
		t.Fatal(diags)
	}
	for _, tok := range toks {
		if tok.Span.File != 7 || tok.Span.End < tok.Span.Start || tok.Line < 1 || tok.Col < 1 {
			t.Fatalf("invalid span for %+v", tok)
		}
	}
	// '42' starts at byte 19, line 2, col 9
	found := false
	for _, tok := range toks {
		if tok.Kind == TokInt && tok.Text == "42" {
			found = true
			if tok.Span.Start != 19 || tok.Line != 2 || tok.Col != 9 {
				t.Fatalf("bad position for 42: %+v", tok)
			}
		}
	}
	if !found {
		t.Fatal("int token missing")
	}
}

func TestLexerRejectsBOMAndUnterminatedString(t *testing.T) {
	_, diags := Lex([]byte("\xEF\xBB\xBFgraph A {}"), 1)
	if len(diags) == 0 || diags[0].Code != contract.DiagInvalidSyntax {
		t.Fatalf("BOM not rejected: %+v", diags)
	}
	_, diags = Lex([]byte(`var s = "unterminated`), 1)
	if len(diags) == 0 || diags[0].Code != contract.DiagInvalidSyntax {
		t.Fatalf("unterminated string not rejected: %+v", diags)
	}
}

func TestLexerFuzzNoPanic(t *testing.T) {
	inputs := []string{"", " ", "\n", "\"", "//", "/*", "#", "0x", "1e", "\xff\xfe", strings.Repeat("a+b\n", 100)}
	for _, s := range inputs {
		_, _ = Lex([]byte(s), 1)
	}
}

func FuzzLexer(f *testing.F) {
	for _, seed := range []string{"graph A {}", "var s = \"a\nb\"", "#AABBCC", "/*\n*/", "\xEF\xBB\xBF", "1e-5"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		toks, _ := Lex(src, 1)
		for _, tok := range toks {
			if tok.Span.End < tok.Span.Start {
				t.Fatalf("invalid span: %+v", tok)
			}
		}
	})
}
