package lexer

import (
	"strings"
	"testing"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/grammar"
)

func lex(t *testing.T, src string) ([]Token, []contract.Diagnostic) {
	t.Helper()
	e, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	return e.Tokenize([]byte(src), 1)
}

func kinds(toks []Token) []grammar.TokenKind {
	out := make([]grammar.TokenKind, 0, len(toks))
	for _, tok := range toks {
		out = append(out, tok.Kind)
	}
	return out
}

func has(toks []Token, kind grammar.TokenKind) bool {
	for _, t := range toks {
		if t.Kind == kind {
			return true
		}
	}
	return false
}

func TestSpecLoadsAllAuthorities(t *testing.T) {
	s, err := grammar.Default()
	if err != nil {
		t.Fatal(err)
	}
	if s.RuleCount() != 124 || s.DecisionCount() != 85 || len(s.Precedence()) != 11 {
		t.Fatalf("spec incomplete: rules=%d decisions=%d prec=%d", s.RuleCount(), s.DecisionCount(), len(s.Precedence()))
	}
	if len(s.Operators()) == 0 || len(s.Literals()) == 0 {
		t.Fatal("spec missing operator or literal tables")
	}
}

func TestLexerMODE1AndNLSEMI(t *testing.T) {
	toks, diags := lex(t, "var a int = 1\nvar b int = a +\n  2\n")
	if len(diags) != 0 {
		t.Fatalf("unexpected diags: %+v", diags)
	}
	if !has(toks, grammar.TokEOS) {
		t.Fatal("NLSEMI EOS not inserted (G-001/G-002)")
	}
	for i, tok := range toks {
		if tok.Kind == grammar.TokEOS && i > 0 && toks[i-1].Kind == grammar.TokPLUS {
			t.Fatal("EOS inserted after binary operator continuation")
		}
	}
}

func TestLexerLongestOperatorsAndLiterals(t *testing.T) {
	src := "var x int = 0x1F\nvar f float = 0x1.8p2\nvar c Color = #AABBCCDD\nvar s string = \"line1\nline2\"\nvar r string = `raw`\na >>= 2\n"
	toks, diags := lex(t, src)
	if len(diags) != 0 {
		t.Fatalf("unexpected diags: %+v", diags)
	}
	for _, want := range []struct {
		kind grammar.TokenKind
		text string
	}{{grammar.TokHEX_LIT, "0x1F"}, {grammar.TokHEX_FLOAT_LIT, "0x1.8p2"},
		{grammar.TokCOLOR_HEX_LIT, "#AABBCCDD"}, {grammar.TokRSHIFT_ASSIGN, ">>="},
		{grammar.TokRAW_STRING_LIT, "`raw`"}} {
		found := false
		for _, tok := range toks {
			if tok.Kind == want.kind && tok.Text == want.text {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing token %s %q in %v", want.kind, want.text, kinds(toks))
		}
	}
}

func TestLexerSpanLineColAndKeywords(t *testing.T) {
	toks, diags := lex(t, "graph A {}\nvar x = 42\n")
	if len(diags) != 0 {
		t.Fatal(diags)
	}
	for _, tok := range toks {
		if tok.Span.File != 1 || tok.Span.End < tok.Span.Start || tok.Line < 1 || tok.Col < 1 {
			t.Fatalf("invalid span: %+v", tok)
		}
	}
	found := false
	for _, tok := range toks {
		if tok.Kind == grammar.TokDECIMAL_LIT && tok.Text == "42" {
			found = true
			if tok.Span.Start != 19 || tok.Line != 2 || tok.Col != 9 {
				t.Fatalf("bad position for 42: %+v", tok)
			}
		}
		if tok.Text == "graph" && tok.Kind != grammar.TokGRAPH {
			t.Fatalf("keyword 'graph' not typed: %+v", tok)
		}
	}
	if !found {
		t.Fatal("literal 42 missing")
	}
}

func TestLexerRejectsBOMAndUnterminated(t *testing.T) {
	for _, src := range []string{"\xEF\xBB\xBFgraph A {}", `var s = "unterminated`, "/* unterminated"} {
		_, diags := lex(t, src)
		if len(diags) == 0 || diags[0].Code != contract.DiagInvalidSyntax || diags[0].Phase != contract.PhaseParse {
			t.Fatalf("malformed input accepted or untyped diag: %q -> %+v", src, diags)
		}
	}
}

func TestLexerCommentsChannel1AndNoFalseEOF(t *testing.T) {
	toks, diags := lex(t, "// lead\n/* block\ncomment */\nfunc F() {}")
	if len(diags) != 0 {
		t.Fatal(diags)
	}
	if !has(toks, grammar.TokFUNC) || !has(toks, grammar.TokEOF) {
		t.Fatal("comments swallowed real tokens")
	}
	for _, tok := range toks {
		if tok.Channel != 0 {
			t.Fatalf("channel1 comment leaked into channel 0: %+v", tok)
		}
	}
}

func TestLexerFuzzNoPanic(t *testing.T) {
	e, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{"", " ", "\n", "\"", "//", "/*", "#", "0x", "1e", "\xff\xfe", strings.Repeat("a+b\n", 100)} {
		_, _ = e.Tokenize([]byte(src), 1)
	}
}

func FuzzLexer(f *testing.F) {
	for _, seed := range []string{"graph A {}", "var s = \"a\nb\"", "#AABBCCDD", "a >>= 2", "\xEF\xBB\xBF", "0x1.8p2"} {
		f.Add([]byte(seed))
	}
	e, err := Default()
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		toks, _ := e.Tokenize(src, 1)
		for _, tok := range toks {
			if tok.Span.End < tok.Span.Start {
				t.Fatalf("invalid span: %+v", tok)
			}
		}
	})
}
