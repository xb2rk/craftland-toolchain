package lexer

import (
	"encoding/json"
	"os"
	"testing"
)

// Golden token streams generated from V1's hand lexer
// (V1 internal/parser/lexer_hand.go LexHand — snapshot at tag v1.0.0) with
// test-only scaffolding, canonicalized to a shared vocabulary:
// literal classes collapse to INT/FLOAT/STRING/..., keywords and
// operators canonicalize to their spelling, EOS text is ignored
// (V1 EOS may carry the newline/comment text; ours carries "\n").
// The golden file is ported verbatim from V3 — it is the
// independent V1 oracle for this lexer, so it must never be
// regenerated from this package's own output. (Regeneration
// recipe lives in .agents/v2.5/benchmarks.md Phase A notes.)

type equivGoldenCase struct {
	Name   string      `json:"name"`
	Src    string      `json:"src"`
	Tokens [][2]string `json:"tokens"`
}

func canonKind(k Kind) string {
	switch k {
	case Ident:
		return "IDENT"
	case IntLit:
		return "INT"
	case FloatLit:
		return "FLOAT"
	case ImagLit:
		return "IMAG"
	case StringLit:
		return "STRING"
	case RawStringLit:
		return "RAWSTRING"
	case RuneLit:
		return "RUNE"
	case ColorLit:
		return "COLORHEX"
	case BoolLit:
		return "BOOL"
	case NilLit:
		return "NIL"
	case EOS:
		return "EOS"
	}
	return k.String()
}

func TestLexEquivGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/equiv/golden.json")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var cases []equivGoldenCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatalf("parse golden: %v", err)
	}
	if len(cases) == 0 {
		t.Fatalf("empty golden")
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			toks, diags := Lex(1, tc.Name+".fcg", []byte(tc.Src))
			// BOM and multiline-string cases are lexically valid in
			// both lexers; any diagnostic here is a divergence.
			if len(diags) != 0 {
				t.Fatalf("diags: %+v", diags)
			}
			var got [][2]string
			for _, tok := range toks {
				if tok.Kind == EOF {
					continue
				}
				canon := canonKind(tok.Kind)
				text := tok.Text
				if canon == "EOS" {
					text = ""
				}
				got = append(got, [2]string{canon, text})
			}
			if len(got) != len(tc.Tokens) {
				t.Fatalf("len got=%d want=%d\n got=%v\nwant=%v", len(got), len(tc.Tokens), got, tc.Tokens)
			}
			for i := range got {
				if got[i] != tc.Tokens[i] {
					t.Fatalf("i=%d got=%v want=%v\n got=%v\nwant=%v", i, got[i], tc.Tokens[i], got, tc.Tokens)
				}
			}
		})
	}
}
