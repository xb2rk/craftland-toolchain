package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"craftland/compiler/internal/parser/antlroracle"
	"craftland/compiler/internal/syntax"
)

// dumpNode is the canonical tree serialization used by differential
// tests: rule kinds, terminal text/type/channel/position, structure.
func dumpNode(n *syntax.Node) string {
	var sb strings.Builder
	var walk func(n *syntax.Node, depth int)
	walk = func(n *syntax.Node, depth int) {
		pad := strings.Repeat("  ", depth)
		if n.Kind == syntax.KindNone {
			fmt.Fprintf(&sb, "%sT%d %q @%d:%d ch%d\n", pad, int(n.TokType), n.Tok, n.Line, n.Col, n.Channel)
			return
		}
		if n.Kind == syntax.KindError {
			fmt.Fprintf(&sb, "%sERROR(%s)\n", pad, n.RawRule)
			return
		}
		fmt.Fprintf(&sb, "%s%s\n", pad, n.Kind.String())
		for _, c := range n.Children {
			walk(c, depth+1)
		}
	}
	walk(n, 0)
	return sb.String()
}

func antlrParse(src string) (*syntax.Node, int) {
	var s antlroracle.Source
	tree, errs := s.Parse(src)
	return syntax.Build(tree, s.RuleNames()), errs
}

func handParse(src string) (*syntax.Node, int) {
	return HandSource{}.Parse(src)
}

// compareParses reports a mismatch message or "" when the parsers
// agree. Valid inputs (both zero errors) must produce identical
// trees; invalid inputs must at least agree on rejection.
func compareParses(path, src string) string {
	want, wantErrs := antlrParse(src)
	got, gotErrs := handParse(src)
	if (wantErrs > 0) != (gotErrs > 0) {
		return fmt.Sprintf("%s: accept mismatch antlrErrs=%d handErrs=%d", path, wantErrs, gotErrs)
	}
	if wantErrs > 0 {
		return ""
	}
	wd, gd := dumpNode(want), dumpNode(got)
	if wd == gd {
		return ""
	}
	return path + ": tree mismatch\n" + firstDiff(wd, gd)
}

func firstDiff(want, got string) string {
	wl := strings.Split(want, "\n")
	gl := strings.Split(got, "\n")
	n := len(wl)
	if len(gl) > n {
		n = len(gl)
	}
	for i := 0; i < n; i++ {
		var w, g string
		if i < len(wl) {
			w = wl[i]
		}
		if i < len(gl) {
			g = gl[i]
		}
		if w != g {
			lo := i - 3
			if lo < 0 {
				lo = 0
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "first diff at dump line %d:\n--- antlr\n", i)
			for j := lo; j < i+4 && j < len(wl); j++ {
				sb.WriteString(wl[j] + "\n")
			}
			sb.WriteString("--- hand\n")
			for j := lo; j < i+4 && j < len(gl); j++ {
				sb.WriteString(gl[j] + "\n")
			}
			return sb.String()
		}
	}
	return "trees differ"
}

var equivSnippets = map[string]string{
	"call-stmt":             "graph G { func f() { foo(a, b); } }",
	"start-call":            "graph G { func f() { start foo(a); } }",
	"modify":                "graph G { func f() { x = 1; x += 2; x++; } }",
	"funcpoint":             "graph G { func f() { x = func() string { return \"\"; }; } }",
	"generic-vs-less":       "graph G { func f() { if a < b > c { } } }",
	"generic2":              "graph G { func f() { var x = a.b<int>(1); } }",
	"generic3":              "graph G { func f() { var x = a<int>; } }",
	"braces-empty":          "graph G { func f() { var a = {}; } }",
	"braces-list":           "graph G { func f() { var a = {1, 2}; } }",
	"braces-map":            "graph G { func f() { var a = {\"k\": 1}; } }",
	"braces-tuple":          "graph G { func f() { var a = {x = 1}; } }",
	"tuple-type":            "graph G { func f() { var a = MyTuple{x = 1}; } }",
	"chain":                 "graph G { func f() { var a = x.b[0].c(d)[1]; } }",
	"neg-numbers":           "graph G { func f() { var a = -5; var b = -0x1F; var c = -1.5; } }",
	"typeof":                "graph G { func f() { var t = typeof(int); } }",
	"out-proper":            "graph G { func f() { foo(out var x, 1); } }",
	"cast":                  "graph G { func f() { var x = a as int; } }",
	"cast-chain":            "graph G { func f() { var x = a as int as string; } }",
	"empty-graph":           "graph G {}",
	"locstr":                "graph G { func f() { var s = LocString { \"k\", {\"a\"} }; } }",
	"semi-variants":         "graph G { func f() { ; x = 1;;\n y = 2 } }",
	"for-forms":             "graph G { func f() { for i = 0, 10 { } for k, v in xs { } } }",
	"hdr-funcpoint":         "define Widget : func(int) int\n",
	"hdr-alias-decorator":   "[tag]\nalias MyInt = int\n",
	"hdr-enum-elem-decor":   "enum E {\n [tag]\n A\n}\n",
	"hdr-component-bridge":  "[bridging]\ncomponent C {\n X int\n}\n",
	"hdr-component-combine": "[combine int]\ncomponent C {\n X int\n}\n",
	"hdr-func-decorator":    "[tag]\nfunc Foo(int a)\n",
	"hdr-declare-graph":     "declare graph G {\n P int\n func F()\n}\n",
	"anon-local":            "graph G { func f() { var g = func() int { return 1 }; } }",
	"hdr-tuple":             "tuple Pair {\n A int\n B string\n}\n",
	"graph-import-part":     "import Foo as Bar from \"./foo.fcc\"\ngraph G {}",
	"hdr-identlit":          "component C {\n X int = Color.Red\n}\n",
	"hdr-identlit-complex":  "component C {\n X int = entity<Player>.Foo\n Y int = List<int>.Bar\n}\n",
	"color-lit":             "graph G { func f() { var c = #FF0000; } }",
	"vector-lit":            "graph G { func f() { var v = Vector3{1, 2, 3}; } }",
	"entity-type":           "graph G { func f() { var e entity<Player>; } }",
}

// ambiguousSnippets are inputs both readings of which complete
// cleanly (genuinely ambiguous under the grammar): the hand parser
// resolves them by alternative order, ANTLR by simulation priority,
// so only accept/reject agreement is asserted for these.
var ambiguousSnippets = map[string]string{
	"generic-call": "graph G { func f() { var x = a<List<int>>(1); } }",
}

func runEquiv(t *testing.T, items map[string]string, files []string) {
	t.Helper()
	var failures []string
	check := func(path, src string) {
		if msg := compareParses(path, src); msg != "" {
			failures = append(failures, msg)
		}
	}
	for name, src := range items {
		check("snippet/"+name, src)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		check(f, string(data))
		if len(failures) >= 10 {
			break
		}
	}
	if len(failures) > 0 {
		t.Fatalf("%d mismatch(es) (first %d):\n%s", len(failures), len(failures), strings.Join(failures, "\n---\n"))
	}
}

// TestHandParserMatchesANTLRFixtures compares hand vs ANTLR trees on
// curated snippets and all in-repo fixtures.
func TestHandParserMatchesANTLRFixtures(t *testing.T) {
	files := collectSources(t, []string{filepath.Join("..", "..", "testdata", "fixtures")})
	runEquiv(t, equivSnippets, files)
	for name, src := range ambiguousSnippets {
		_, wantErrs := antlrParse(src)
		_, gotErrs := handParse(src)
		if (wantErrs > 0) != (gotErrs > 0) {
			t.Fatalf("ambiguous snippet %s: accept mismatch antlrErrs=%d handErrs=%d", name, wantErrs, gotErrs)
		}
	}
	t.Logf("fixtures+snippets equal (%d files, %d snippets)", len(files), len(equivSnippets))
}

// kindCoverageAllowlist lists grammar kinds legitimately absent from
// the fixture+project corpus, with reasons. Anything else missing is
// a coverage hole: new grammar rules must add fixtures exercising
// them before they can merge.
var kindCoverageAllowlist = map[syntax.Kind]string{}

// TestKindCoverageAcrossCorpus walks hand-parsed trees over fixtures
// (and project Assets when FC_EQUIV_PROJECTS_ROOT is set) and asserts
// every grammar kind is exercised or allowlisted.
func TestKindCoverageAcrossCorpus(t *testing.T) {
	roots := []string{filepath.Join("..", "..", "testdata", "fixtures")}
	if projRoot := os.Getenv("FC_EQUIV_PROJECTS_ROOT"); projRoot != "" {
		names := map[string]bool{}
		for _, n := range strings.Split(os.Getenv("FC_EQUIV_PROJECTS"), ",") {
			if n = strings.TrimSpace(n); n != "" {
				names[n] = true
			}
		}
		entries, err := os.ReadDir(projRoot)
		if err != nil {
			t.Fatalf("FC_EQUIV_PROJECTS_ROOT: %v", err)
		}
		for _, e := range entries {
			if !e.IsDir() || (len(names) > 0 && !names[e.Name()]) {
				continue
			}
			assets := filepath.Join(projRoot, e.Name(), "Assets")
			if st, err := os.Stat(assets); err == nil && st.IsDir() {
				roots = append(roots, assets)
			}
		}
	}
	files := collectSources(t, roots)
	covered := map[syntax.Kind]bool{}
	var walk func(n *syntax.Node)
	walk = func(n *syntax.Node) {
		if n == nil {
			return
		}
		if n.Kind >= 0 {
			covered[n.Kind] = true
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		root, _ := handParse(string(data))
		walk(root)
	}
	for _, src := range equivSnippets {
		root, _ := handParse(src)
		walk(root)
	}
	var missing []string
	for k := syntax.Kind(0); k < syntax.KindCount; k++ {
		if !covered[k] {
			if _, ok := kindCoverageAllowlist[k]; !ok {
				missing = append(missing, fmt.Sprintf("%s (%d)", k.String(), int(k)))
			}
		}
	}
	if len(missing) > 0 {
		t.Fatalf("grammar kinds not exercised by corpus (%d files): %s", len(files), strings.Join(missing, ", "))
	}
	t.Logf("kind coverage complete over %d files (allowlisted: %d)", len(files), len(kindCoverageAllowlist))
}

// TestHandParserMatchesANTLRProjects compares hand vs ANTLR trees on
// real project Assets when FC_EQUIV_PROJECTS_ROOT is set.
func TestHandParserMatchesANTLRProjects(t *testing.T) {
	projRoot := os.Getenv("FC_EQUIV_PROJECTS_ROOT")
	if projRoot == "" {
		t.Skip("set FC_EQUIV_PROJECTS_ROOT for project equivalence")
	}
	names := map[string]bool{}
	for _, n := range strings.Split(os.Getenv("FC_EQUIV_PROJECTS"), ",") {
		if n = strings.TrimSpace(n); n != "" {
			names[n] = true
		}
	}
	entries, err := os.ReadDir(projRoot)
	if err != nil {
		t.Fatalf("FC_EQUIV_PROJECTS_ROOT: %v", err)
	}
	var roots []string
	for _, e := range entries {
		if !e.IsDir() || (len(names) > 0 && !names[e.Name()]) {
			continue
		}
		assets := filepath.Join(projRoot, e.Name(), "Assets")
		if st, err := os.Stat(assets); err == nil && st.IsDir() {
			roots = append(roots, assets)
		}
	}
	files := collectSources(t, roots)
	sort.Strings(files)
	runEquiv(t, nil, files)
	t.Logf("project assets equal (%d files)", len(files))
}
