package lexer_test

import (
	"slices"
	"testing"

	"craftland/compiler/internal/frontend/lexer"
)

func containsAll(t *testing.T, group string, list []string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !slices.Contains(list, w) {
			t.Errorf("%s missing %q (has %v)", group, w, list)
		}
	}
}

func TestGrammarFactsCategories(t *testing.T) {
	f := lexer.GrammarFacts()
	containsAll(t, "control", f.Control, "if", "else", "for", "return", "switch")
	containsAll(t, "declaration", f.Declaration, "define", "func", "component", "import", "event")
	containsAll(t, "operator", f.Operator, "as", "out", "typeof")
	containsAll(t, "special", f.Special, "thisEntity", "globalEntity")
	containsAll(t, "storageType", f.StorageType, "int", "string", "List", "entity", "Vector3")
	containsAll(t, "constant", f.Constant, "true", "false", "nil")
	containsAll(t, "operators", f.Operators, ":=", "==", "&&", "+=", "<<=")
	containsAll(t, "punctuation", f.Punctuation, "(", "{", ".", ",", ":")

	// Deterministic: classifying the keyword table twice
	// yields identical slices (table order preserved).
	f2 := lexer.GrammarFacts()
	if !slices.Equal(f.Control, f2.Control) || !slices.Equal(f.Declaration, f2.Declaration) ||
		!slices.Equal(f.Operators, f2.Operators) || !slices.Equal(f.Punctuation, f2.Punctuation) {
		t.Fatal("GrammarFacts not deterministic")
	}
	// Every keyword spelling appears in exactly one category.
	seen := map[string]int{}
	for _, list := range [][]string{f.Control, f.Declaration, f.Operator, f.Special, f.StorageType, f.Constant} {
		for _, s := range list {
			seen[s]++
		}
	}
	for s, n := range seen {
		if n != 1 {
			t.Errorf("keyword %q in %d categories", s, n)
		}
	}
}
