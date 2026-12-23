package lexer

import (
	"testing"
)

func kindsTexts(toks []Token) []string {
	out := []string{}
	for _, tok := range toks {
		out = append(out, tok.Text)
	}
	return out
}

func TestLexBasicTokens(t *testing.T) {
	toks, diags := Lex("A.fcg", "static graph G {\n  Count int = 0x1F\n}\n")
	if len(diags) != 0 {
		t.Fatalf("diags: %v", diags)
	}
	want := []string{"static", "graph", "G", "{", "Count", "int", "=", "0x1F", "}"}
	got := kindsTexts(toks)
	if len(got) < len(want) {
		t.Fatalf("tokens %v want prefix %v", got, want)
	}
	for i, w := range want {
		if got[i] != w {
			t.Fatalf("token %d = %q want %q (all %v)", i, got[i], w, got)
		}
	}
	if toks[len(toks)-1].Kind != EOF {
		t.Fatal("must end with EOF")
	}
	// Span of Count is line 2.
	for _, tok := range toks {
		if tok.Text == "Count" && tok.Span.Line != 2 {
			t.Fatalf("Count span = %+v want line 2", tok.Span)
		}
	}
}

func TestLexLiterals(t *testing.T) {
	src := "1.5e3 42 #FF0000FF \"a\\nb\" `raw\\ntext` \"multi\nline\" tail"
	toks, diags := Lex("A.fcg", src)
	if len(diags) != 0 {
		t.Fatalf("diags: %v", diags)
	}
	kinds := []Kind{}
	for _, tok := range toks {
		if tok.Kind != EOF {
			kinds = append(kinds, tok.Kind)
		}
	}
	want := []Kind{FloatLit, IntLit, ColorLit, StringLit, RawStringLit, StringLit, Ident}
	if len(kinds) != len(want) {
		t.Fatalf("kinds %v want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("kind %d = %v want %v", i, kinds[i], want[i])
		}
	}
	// Token after the multi-line literal must be on line 2.
	last := toks[len(toks)-2]
	if last.Text != "tail" || last.Span.Line != 2 {
		t.Fatalf("post-multiline token = %+v want tail at line 2", last)
	}
}

func TestLexCommentsAndOperators(t *testing.T) {
	toks, diags := Lex("A.fcg", "// hi\n/* block\n*/ a<<=2 >>= 1 && b || c ++ d-- e::f")
	if len(diags) != 0 {
		t.Fatalf("diags: %v", diags)
	}
	texts := kindsTexts(toks)
	joined := ""
	for _, s := range texts {
		joined += s + " "
	}
	for _, want := range []string{"<<=", ">>=", "&&", "||", "++", "--", "::"} {
		found := false
		for _, s := range texts {
			if s == want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing operator %q in %q", want, joined)
		}
	}
}

func TestLexUnterminatedStringDiagnoses(t *testing.T) {
	_, diags := Lex("A.fcg", "\"oops")
	if len(diags) == 0 {
		t.Fatal("unterminated string must diagnose")
	}
	if diags[0].Code != "lex-error" {
		t.Fatalf("code = %q", diags[0].Code)
	}
}

func FuzzLexNoPanic(f *testing.F) {
	f.Add("static graph G { func F(x int) int { return x*2 } }")
	f.Add("\"unterminated")
	f.Add("List<Map<string,int>> #FF00 `raw`")
	f.Fuzz(func(t *testing.T, src string) {
		toks, _ := Lex("Fuzz.fcg", src)
		if len(toks) == 0 || toks[len(toks)-1].Kind != EOF {
			t.Fatal("token stream must always end with EOF")
		}
		// Spans must be monotonic non-decreasing in line.
		lastLine := 1
		for _, tok := range toks {
			if tok.Span.Line < lastLine {
				t.Fatalf("line went backwards: %+v", tok)
			}
			lastLine = tok.Span.Line
		}
	})
}
