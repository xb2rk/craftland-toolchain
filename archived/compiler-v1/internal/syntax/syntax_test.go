package syntax_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"craftland/compiler/internal/parser/antlr"
	"craftland/compiler/internal/parser/antlroracle"
	"craftland/compiler/internal/syntax"
)

// TestKindMatchesRuleNames pins the generated Kind table to the parser
// rule-name order (D-049): a grammar regeneration that reorders rules
// must fail here first.
func TestKindMatchesRuleNames(t *testing.T) {
	src := &antlroracle.Source{}
	src.Parse("")
	names := src.RuleNames()
	if len(names) != syntax.KindCount {
		t.Fatalf("RuleNames() = %d rules, syntax.KindCount = %d", len(names), syntax.KindCount)
	}
	for i, name := range names {
		if got := syntax.Kind(i).String(); got != name {
			t.Fatalf("Kind(%d).String() = %q, want rule %q", i, got, name)
		}
	}
	if syntax.KindNone.String() != "none" || syntax.KindError.String() != "error" {
		t.Fatalf("sentinel names = %q/%q, want none/error", syntax.KindNone, syntax.KindError)
	}
}

// TestTokKindMatchesLexerVocabulary pins TokKind to the NAME-form lines
// of FCGLexer.tokens (name=number). Literal-form lines ('('=61 etc.) name
// the same token types through the generated L_PAREN-style constants and
// are covered by the aliasing in tokind.go, not by this name table.
func TestTokKindMatchesLexerVocabulary(t *testing.T) {
	path := filepath.Join("..", "parser", "grammar", "FCGLexer.tokens")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, line := range strings.Split(string(data), "\n") {
		name, num, ok := strings.Cut(line, "=")
		if !ok || name == "" || name[0] < 'A' || name[0] > 'Z' {
			continue
		}
		want, err := strconv.Atoi(strings.TrimSpace(num))
		if err != nil {
			t.Fatalf("tokens line %q: bad number %v", line, err)
		}
		got, found := syntax.TokKindByName(name)
		if !found {
			t.Fatalf("TokKindByName(%q) not found, tokens file says %d", name, want)
		}
		if int(got) != want {
			t.Fatalf("TokKindByName(%q) = %d, tokens file says %d", name, int(got), want)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no NAME-form token lines checked; vocabulary path wrong?")
	}
	if syntax.TokIdentifier != 60 {
		t.Fatalf("TokIdentifier = %d, want 60 (legacy TokType==60 sites)", int(syntax.TokIdentifier))
	}
	t.Logf("checked %d named token kinds against FCGLexer.tokens", checked)
}

type chan0Tok struct {
	text string
	typ  int
}

// legacyHash recomputes the ast.go hashNode digest from an independent
// ANTLR-tree walk: main-channel terminals in document order.
func legacyHash(toks []chan0Tok) string {
	h := sha256.New()
	for _, tok := range toks {
		fmt.Fprintf(h, "%d\x00%s\x00", tok.typ, tok.text)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func compareNode(t *testing.T, file string, at antlr.Tree, n *syntax.Node, toks *[]chan0Tok) {
	t.Helper()
	if tn, ok := at.(antlr.TerminalNode); ok {
		sym := tn.GetSymbol()
		if !n.IsTerminal() {
			t.Fatalf("%s: terminal token %q mapped to non-terminal node kind %v", file, sym.GetText(), n.Kind)
		}
		if n.Tok != sym.GetText() || int(n.TokType) != sym.GetTokenType() ||
			n.Channel != sym.GetChannel() || n.Line != sym.GetLine() || n.Col != sym.GetColumn() {
			t.Fatalf("%s: terminal mismatch: node %+v vs symbol text=%q type=%d ch=%d %d:%d",
				file, *n, sym.GetText(), sym.GetTokenType(), sym.GetChannel(), sym.GetLine(), sym.GetColumn())
		}
		if sym.GetChannel() == 0 {
			*toks = append(*toks, chan0Tok{text: sym.GetText(), typ: sym.GetTokenType()})
		}
		return
	}
	rc, ok := at.(antlr.RuleContext)
	if !ok {
		if n.Kind != syntax.KindError {
			t.Fatalf("%s: unclassifiable tree node mapped to kind %v, want KindError", file, n.Kind)
		}
		return
	}
	if want := syntax.Kind(rc.GetRuleIndex()); n.Kind != want {
		t.Fatalf("%s: rule node kind = %v, want %v", file, n.Kind, want)
	}
	children := rc.GetChildren()
	if len(n.Children) != len(children) {
		t.Fatalf("%s: kind %v child count = %d, want %d", file, n.Kind, len(n.Children), len(children))
	}
	for i, child := range children {
		compareNode(t, file, child, n.Children[i], toks)
	}
}

// TestBuildMatchesANTLRTreeOnCorpus is the V2-1 equivalence gate: for
// every fixture source, the typed tree must mirror the ANTLR tree
// node-for-node (kind, token fields, child order) and Hash() must equal
// the legacy hashNode digest computed by an independent walk.
func TestBuildMatchesANTLRTreeOnCorpus(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "fixtures")
	src := &antlroracle.Source{}
	files := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".fcg" && ext != ".fcc" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		tree, _ := src.Parse(string(data))
		node := syntax.Build(tree, src.RuleNames())
		var toks []chan0Tok
		compareNode(t, path, tree, node, &toks)
		if got, want := node.Hash(), legacyHash(toks); got != want {
			t.Fatalf("%s: Hash() = %s, legacy hashNode = %s", path, got, want)
		}
		files++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 40 {
		t.Fatalf("only %d fixture sources checked; corpus path wrong?", files)
	}
	t.Logf("equivalence verified on %d fixture sources", files)
}
