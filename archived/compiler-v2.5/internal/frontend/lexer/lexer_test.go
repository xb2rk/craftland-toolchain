package lexer

import (
	"testing"

	"craftland/compiler-v2.5/internal/contract"
)

func kinds(toks []Token) []Kind {
	out := make([]Kind, 0, len(toks))
	for _, t := range toks {
		out = append(out, t.Kind)
	}
	return out
}

func TestLex_BasicTokens(t *testing.T) {
	src := "graph G { var x int = 42\n return x }"
	toks, diags := Lex(1, "a.fcg", []byte(src))
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	got := kinds(toks)
	want := []Kind{KwGraph, Ident, LBrace, KwVar, Ident, KwInt, Assign, IntLit, EOS, KwReturn, Ident, RBrace, EOF}
	if len(got) != len(want) {
		t.Fatalf("kinds=%v want=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("i=%d got=%v want=%v all=%v", i, got[i], want[i], got)
		}
	}
}

func TestLex_OperatorsLongestFirst(t *testing.T) {
	src := "<<= >>= := == != <= >= += -= *= /= %= &= ^= |= ++ -- && || < > = + - * / % & | ^ ! ~"
	toks, diags := Lex(1, "ops.fcg", []byte(src))
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	want := []Kind{ShlEq, ShrEq, Define, Eq, Neq, Lte, Gte, PlusEq, MinusEq, StarEq, SlashEq, PercentEq, AmpEq, CaretEq, PipeEq, PlusPlus, MinusMinus, AndAnd, OrOr, Lt, Gt, Assign, Plus, Minus, Star, Slash, Percent, Amp, Pipe, Caret, Bang, Tilde, EOF}
	got := kinds(toks)
	if len(got) != len(want) {
		t.Fatalf("len got=%d want=%d got=%v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("i=%d got=%v want=%v all=%v", i, got[i], want[i], got)
		}
	}
}

func TestLex_Literals(t *testing.T) {
	src := "0 123 0xFF 0b1010 0o77 1_000 3.14 1e9 0x1.fp2 3i 1.5i \"hi\" `raw` 'r' #AABBCC true false nil"
	toks, diags := Lex(1, "lit.fcg", []byte(src))
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	want := []Kind{IntLit, IntLit, IntLit, IntLit, IntLit, IntLit, FloatLit, FloatLit, FloatLit, ImagLit, ImagLit, StringLit, RawStringLit, RuneLit, ColorLit, BoolLit, BoolLit, NilLit, EOF}
	got := kinds(toks)
	if len(got) != len(want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("i=%d got=%v want=%v text=%q", i, got[i], want[i], toks[i].Text)
		}
	}
}

func TestLex_NLSEMI(t *testing.T) {
	src := "return\nx = 1\n}"
	toks, diags := Lex(1, "nl.fcg", []byte(src))
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	got := kinds(toks)
	want := []Kind{KwReturn, EOS, Ident, Assign, IntLit, EOS, RBrace, EOF}
	if len(got) != len(want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("i=%d got=%v want=%v all=%v", i, got[i], want[i], got)
		}
	}
}

func TestLex_Comments(t *testing.T) {
	src := "a // line\n b /* block */ c /* multi\nline */\n d"
	toks, diags := Lex(1, "c.fcg", []byte(src))
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	got := kinds(toks)
	// "a" EOS-capable then newline => EOS, b, c, multiline block comment after EOS-capable? c is ident EOS-capable then block comment spanning lines emits EOS.
	want := []Kind{Ident, EOS, Ident, Ident, EOS, Ident, EOF}
	if len(got) != len(want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
}

func TestLex_Span(t *testing.T) {
	toks, diags := Lex(contract.FileID(7), "x.fcg", []byte("ab\ncd"))
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	if toks[0].Span.File != 7 || toks[0].Span.StartLine != 1 || toks[0].Span.StartCol != 1 {
		t.Fatalf("span0=%+v", toks[0].Span)
	}
	// after "ab" + newline => EOS, then "cd" on line 2 col 1
	var cd Token
	for _, tok := range toks {
		if tok.Text == "cd" {
			cd = tok
			break
		}
	}
	if cd.Span.StartLine != 2 || cd.Span.StartCol != 1 {
		t.Fatalf("cd span=%+v", cd.Span)
	}
}

func TestLex_EOSCapableSet(t *testing.T) {
	// V1 MODE1-after set (GRAMMAR §2.7): newline right after `func`
	// inserts no EOS; after `>` it does (V1 asymmetry, `<` does not).
	cases := []struct {
		name string
		src  string
		want []Kind
	}{
		{"func_no_eos", "func\nF", []Kind{KwFunc, Ident, EOF}},
		{"gt_eos", "a >\nb", []Kind{Ident, Gt, EOS, Ident, EOF}},
		{"lt_no_eos", "a <\nb", []Kind{Ident, Lt, Ident, EOF}},
		{"int_kw_eos", "x int\ny", []Kind{Ident, KwInt, EOS, Ident, EOF}},
		{"nbsp_ff_ws", "a b\fc", []Kind{Ident, Ident, Ident, EOF}},
	}
	for _, tc := range cases {
		toks, diags := Lex(1, tc.name+".fcg", []byte(tc.src))
		if len(diags) != 0 {
			t.Fatalf("%s diags: %+v", tc.name, diags)
		}
		got := kinds(toks)
		if len(got) != len(tc.want) {
			t.Fatalf("%s got=%v want=%v", tc.name, got, tc.want)
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Fatalf("%s i=%d got=%v want=%v all=%v", tc.name, i, got[i], tc.want[i], got)
			}
		}
	}
}

func TestLex_LineBreaks_CRLF_CR(t *testing.T) {
	cases := []struct{ name, src string }{
		{"lf", "return\nx\n"},
		{"crlf", "return\r\nx\r\n"},
		{"cr", "return\rx\r"},
	}
	for _, tc := range cases {
		toks, diags := Lex(1, tc.name+".fcg", []byte(tc.src))
		if len(diags) != 0 {
			t.Fatalf("%s diags: %+v", tc.name, diags)
		}
		got := kinds(toks)
		want := []Kind{KwReturn, EOS, Ident, EOS, EOF}
		if len(got) != len(want) {
			t.Fatalf("%s got=%v want=%v", tc.name, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s i=%d got=%v want=%v all=%v", tc.name, i, got[i], want[i], got)
			}
		}
	}
}

func TestLex_Errors(t *testing.T) {
	cases := []struct{ name, src string }{
		{"unterminated_string", "\"abc\nx"},
		{"unterminated_raw", "`abc"},
		{"unterminated_block_comment", "a /* comment"},
		{"invalid_color", "#G0"},
		{"invalid_utf8", "a\xff b"},
		{"unterminated_rune", "'a"},
		{"rune_newline", "'a\nb'"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			toks, diags := Lex(1, tc.name+".fcg", []byte(tc.src))
			if len(diags) == 0 {
				t.Fatalf("expected diagnostics, toks=%v", kinds(toks))
			}
			if len(toks) == 0 || toks[len(toks)-1].Kind != EOF {
				t.Fatalf("stream must still end with EOF, toks=%v", kinds(toks))
			}
		})
	}
}

func TestLex_BOMAndEscapes(t *testing.T) {
	src := "\ufeff\"a\\nb\" 'r' `raw\nline` .5 0x1p2i"
	toks, diags := Lex(1, "bom.fcg", []byte(src))
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	got := kinds(toks)
	want := []Kind{StringLit, RuneLit, RawStringLit, FloatLit, ImagLit, EOF}
	if len(got) != len(want) {
		t.Fatalf("got=%v want=%v texts=%q", got, want, texts(toks))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("i=%d got=%v want=%v all=%v", i, got[i], want[i], got)
		}
	}
}

func texts(toks []Token) []string {
	out := make([]string, len(toks))
	for i, tok := range toks {
		out[i] = tok.Text
	}
	return out
}

func TestLex_MultilineInterpretedString(t *testing.T) {
	// V1 interpretedStringLen accepts line breaks inside "..." (fish-it
	// corpus); rune literals still reject them (checked in TestLex_Errors).
	src := "\"line1\nline2 → end\" x"
	toks, diags := Lex(1, "multi.fcg", []byte(src))
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	got := kinds(toks)
	want := []Kind{StringLit, Ident, EOF}
	if len(got) != len(want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
	// Column after the string counts runes: x sits on line 2.
	if toks[1].Span.StartLine != 2 {
		t.Fatalf("x span=%+v", toks[1].Span)
	}
}

func TestKindStringExhaustive(t *testing.T) {
	for k := Invalid; k <= ShrEq; k++ {
		s := k.String()
		if s == "" || s == "unknown token" {
			t.Fatalf("kind %d has no String() name", int(k))
		}
	}
}
