package lexer

import (
	"testing"

	"craftland/compiler/internal/contract"
)

func lexSrc(src string) ([]Token, []contract.Diagnostic) {
	return Lex(1, "t.fcg", []byte(src))
}

func kinds(toks []Token) []Kind {
	var out []Kind
	for _, tk := range toks {
		out = append(out, tk.Kind)
	}
	return out
}

func TestLexKeywordsAndIdents(t *testing.T) {
	toks, diags := lexSrc("graph Main { func F() {} }")
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	ks := kinds(toks)
	want := []Kind{KwGraph, Ident, LBrace, KwFunc, Ident, LParen, RParen, LBrace, RBrace, RBrace, EOF}
	if len(ks) != len(want) {
		t.Fatalf("kinds=%v want %v", ks, want)
	}
	for i := range want {
		if ks[i] != want[i] {
			t.Fatalf("kinds[%d]=%v want %v (all=%v)", i, ks[i], want[i], ks)
		}
	}
	if toks[1].Text != "Main" || toks[1].Span.File != 1 || toks[1].Span.Path != "t.fcg" {
		t.Fatalf("token span/text: %+v", toks[1])
	}
}

func TestLexNLSEMIViaEOSCapable(t *testing.T) {
	// GRAMMAR 2.7: newline after an EOS-capable token inserts EOS;
	// after a non-capable keyword (func) it does not.
	toks, _ := lexSrc("var x int = 1\nvar y int = 2\n")
	nEOS := 0
	for _, tk := range toks {
		if tk.Kind == EOS {
			nEOS++
		}
	}
	if nEOS != 2 {
		t.Fatalf("EOS count=%d kinds=%v", nEOS, kinds(toks))
	}
	toks, _ = lexSrc("func\nF() {}\n")
	for _, tk := range toks {
		if tk.Kind == EOS && tk.Text == "" {
			// only explicit/inserted NLSEMI have span on the newline; the
			// 'func' newline must not insert one before F.
		}
	}
	if toks[1].Kind != Ident {
		t.Fatalf("after func newline kinds=%v", kinds(toks))
	}
}

func TestLexLiterals(t *testing.T) {
	toks, diags := lexSrc("42 3.5 #FF00FF \"s\" `raw` 'c' true nil")
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	want := []Kind{IntLit, FloatLit, ColorLit, StringLit, RawStringLit, RuneLit, BoolLit, NilLit, EOF}
	ks := kinds(toks)
	if len(ks) != len(want) {
		t.Fatalf("kinds=%v want %v", ks, want)
	}
	for i := range want {
		if ks[i] != want[i] {
			t.Fatalf("kinds[%d]=%v want %v", i, ks[i], want[i])
		}
	}
}

func TestLexOperatorsLongestFirst(t *testing.T) {
	toks, diags := lexSrc("a<<=2 a>>=2 a==b a!=b a&&b a||b a++ a-- a:=1")
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	want := []Kind{Ident, ShlEq, IntLit, Ident, ShrEq, IntLit, Ident, Eq, Ident, Ident, Neq, Ident, Ident, AndAnd, Ident, Ident, OrOr, Ident, Ident, PlusPlus, Ident, MinusMinus, Ident, Define, IntLit, EOF}
	ks := kinds(toks)
	if len(ks) != len(want) {
		t.Fatalf("kinds=%v want %v", ks, want)
	}
	for i := range want {
		if ks[i] != want[i] {
			t.Fatalf("kinds[%d]=%v want %v (all=%v)", i, ks[i], want[i], ks)
		}
	}
}

func TestLexUnterminatedStringDiag(t *testing.T) {
	_, diags := lexSrc("\"abc\n")
	if len(diags) == 0 {
		t.Fatalf("expected lexer diagnostic for unterminated string")
	}
	for _, d := range diags {
		if d.Rule != contract.RuleFrontendLexError || d.Phase != contract.PhaseFrontend {
			t.Fatalf("diag rule/phase: %+v", d)
		}
	}
}

func TestKindStringSingleSource(t *testing.T) {
	// KeywordText and String must agree for every keyword kind.
	for k := KwDefine; k <= KwNil; k++ {
		txt, ok := KeywordText(k)
		if !ok {
			t.Fatalf("keyword kind %d has no text", k)
		}
		if k.String() != txt {
			t.Fatalf("kind %d: String=%q KeywordText=%q", k, k.String(), txt)
		}
	}
	if ShlEq.String() != "<<=" || Define.String() != ":=" {
		t.Fatalf("operator spellings: %q %q", ShlEq.String(), Define.String())
	}
}
