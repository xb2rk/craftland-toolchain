package parser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/source"
)

// invalidCases pins diagnostic counts for the deliberately broken
// inputs under testdata/.../invalid (see cases.json there for the
// rationale). Totals and lex/parse split are the recovery contract:
// a broken construct must stay bounded instead of cascading one
// diagnostic per stray token. Message text is deliberately not
// pinned. Every source file in the directory must have an entry
// and vice versa, so new invalid fixtures cannot sneak in unpinned.
func TestFrontendCorpusInvalidPinned(t *testing.T) {
	dir := fixtureDir(t, "invalid")
	raw, err := os.ReadFile(filepath.Join(dir, "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Cases []struct {
			File  string `json:"file"`
			Total int    `json:"total"`
			Lex   int    `json:"lex"`
			Parse int    `json:"parse"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Cases) == 0 {
		t.Fatalf("empty cases.json")
	}
	pinned := map[string]bool{}
	for _, tc := range fx.Cases {
		pinned[tc.File] = true
		t.Run(tc.File, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(dir, tc.File))
			if err != nil {
				t.Fatal(err)
			}
			bag := &contract.Bag{}
			f := ParseFile(source.File{ID: 1, Path: tc.File, Bytes: b}, bag)
			if f == nil {
				t.Fatalf("nil file")
			}
			items := bag.Items()
			lex, parse := 0, 0
			for _, d := range items {
				switch d.Rule {
				case contract.RuleFrontendLexError:
					lex++
				case contract.RuleFrontendParseError:
					parse++
				default:
					t.Fatalf("unexpected rule %q", d.Rule)
				}
			}
			if len(items) != tc.Total || lex != tc.Lex || parse != tc.Parse {
				t.Fatalf("diags total=%d lex=%d parse=%d, want %d/%d/%d: %+v",
					len(items), lex, parse, tc.Total, tc.Lex, tc.Parse, items)
			}
		})
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".fcg") && !strings.HasSuffix(name, ".fcc") {
			continue
		}
		if !pinned[name] {
			t.Fatalf("invalid fixture %q has no pinned entry in cases.json", name)
		}
	}
}
