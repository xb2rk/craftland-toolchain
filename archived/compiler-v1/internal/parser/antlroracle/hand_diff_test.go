//go:build oracle

// Test-only differential harness (lab/oracle boundary): compiles both V1 hand
// frontend and compiler-v2 Hướng 2 hand frontend, never part of production
// dependency graphs. Verifies token stream and parse-tree equivalence over the
// real corpus and systematic probes.
package antlroracle

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/grammar"
	v2lexer "craftland/compiler-v2/lexer"
	v2parser "craftland/compiler-v2/parser"
	v1parser "craftland/compiler/internal/parser"
)

func normalizeEOF(k grammar.TokenKind) int {
	if k == grammar.TokEOF {
		return -1
	}
	return int(k)
}

func workspaceRoot(t testing.TB) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", ".."))
}

func corpusPaths(t *testing.T) []string {
	t.Helper()
	root := workspaceRoot(t)
	dirs := []string{
		filepath.Join(root, "compiler-v2", "parser", "testdata", "matrix"),
		filepath.Join(root, "compiler", "testdata", "corpus"),
		filepath.Join(root, "compiler", "testdata", "fixtures"),
	}
	// Add the three authority roots from matrix-manifest.json (48 stock + 324 PVZ + 10 authored).
	mb, err := os.ReadFile(filepath.Join(root, "compiler-v2", "parser", "testdata", "matrix-manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Roots []struct {
			Path string `json:"path"`
		} `json:"roots"`
	}
	if err := json.Unmarshal(mb, &manifest); err != nil {
		t.Fatal(err)
	}
	for _, r := range manifest.Roots {
		if r.Path != "" {
			dirs = append(dirs, r.Path)
		}
	}
	var paths []string
	for _, dir := range dirs {
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext == ".fcg" || ext == ".fcc" || ext == ".fcgt" {
				paths = append(paths, path)
			}
			return nil
		})
	}
	if len(paths) < 50 {
		t.Fatalf("too few corpus files: %d", len(paths))
	}
	return paths
}

func splitCh0(toks []v1parser.HandToken) []v1parser.HandToken {
	out := make([]v1parser.HandToken, 0, len(toks))
	for _, tok := range toks {
		if tok.Channel == 0 || tok.Type == v1parser.TokEOF {
			out = append(out, tok)
		}
	}
	return out
}

func lexerProbes() []string {
	return []string{
		"a\n b", "a +\n b", "a >> b", "a >>= 2", "#AABBCCDD", "0x1F", "0x1.8p2",
		"\"line1\nline2\"", "`raw`", "'\\n'", "\\x41", "\\101", "\\u0041",
		"/* c */ x", "// c\n x", "var x int = 1; var y int = 2",
		"a\n/* block */\nb", "List<int>", "a < b || a >= c", "return\n",
	}
}

func TestHandLexerMatchesV1Streams(t *testing.T) {
	paths := corpusPaths(t)
	for _, p := range lexerProbes() {
		paths = append(paths, "probe:"+p)
	}
	for _, path := range paths {
		var data []byte
		var err error
		if strings.HasPrefix(path, "probe:") {
			data = []byte(strings.TrimPrefix(path, "probe:"))
		} else {
			data, err = os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
		}
		src := string(data)
		want, wantErrs := v1parser.LexHand(src)
		got, gotDiags := (&v2lexer.Engine{}).Tokenize(data, contract.FileID(1))
		wantCh0 := splitCh0(want)
		if len(wantCh0) != len(got) {
			t.Fatalf("%s: token count got=%d want=%d", path, len(got), len(wantCh0))
		}
		for i := range got {
			if normalizeEOF(got[i].Kind) != wantCh0[i].Type || got[i].Text != wantCh0[i].Text {
				t.Fatalf("%s: token[%d] got=(%v,%q) want=(%d,%q)",
					path, i, got[i].Kind, got[i].Text, wantCh0[i].Type, wantCh0[i].Text)
			}
		}
		if (wantErrs > 0) != (len(gotDiags) > 0) {
			t.Fatalf("%s: error mismatch want=%d got=%d", path, wantErrs, len(gotDiags))
		}
	}
	t.Logf("hand lexer matched V1 on %d files/probes", len(paths))
}

func TestHandLexerProbesMODE1(t *testing.T) {
	for _, src := range lexerProbes() {
		want, wantErrs := v1parser.LexHand(src)
		got, gotDiags := (&v2lexer.Engine{}).Tokenize([]byte(src), contract.FileID(1))
		wantCh0 := splitCh0(want)
		if len(wantCh0) != len(got) {
			t.Fatalf("probe %q: token count got=%d want=%d", src, len(got), len(wantCh0))
		}
		for i := range got {
			if normalizeEOF(got[i].Kind) != wantCh0[i].Type || got[i].Text != wantCh0[i].Text {
				t.Fatalf("probe %q: token[%d] got=(%v,%q) want=(%d,%q)",
					src, i, got[i].Kind, got[i].Text, wantCh0[i].Type, wantCh0[i].Text)
			}
		}
		if (wantErrs > 0) != (len(gotDiags) > 0) {
			t.Fatalf("probe %q: error mismatch want=%d got=%d", src, wantErrs, len(gotDiags))
		}
	}
}

// TestHandParserMatchesV1Accept gates Hướng 2 hand parser against the V1 hand
// parser (itself differentially verified against ANTLR on 382 files), across
// the authority matrix roots and systematic probes.
func TestHandParserMatchesV1Accept(t *testing.T) {
	paths := corpusPaths(t)
	for _, p := range lexerProbes() {
		paths = append(paths, "probe:"+p)
	}
	for _, path := range paths {
		var data []byte
		var err error
		if strings.HasPrefix(path, "probe:") {
			data = []byte(strings.TrimPrefix(path, "probe:"))
		} else {
			data, err = os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
		}
		_, wantErrs := (v1parser.HandSource{}).Parse(string(data))
		_, gotDiags := v2parser.Parse(data, contract.FileID(1))
		wantAccept := wantErrs == 0
		gotAccept := len(gotDiags) == 0
		if wantAccept != gotAccept {
			t.Fatalf("%s: accept mismatch v1=%v v2=%v diags=%+v", path, wantAccept, gotAccept, gotDiags)
		}
	}
	t.Logf("hand parser matched V1 accept/reject on %d files/probes", len(paths))
}

// TestOracleRuleCoverage124 locks that the 382 authority files exercise all
// 124 FCGParser.g4 rules. Requires ORACLE_FULL_OUT directory produced by
// ORACLE_FULL_RULES=1 bash lab/grammar-oracle/run.sh (skipped otherwise).
func TestOracleRuleCoverage124(t *testing.T) {
	dir := os.Getenv("ORACLE_FULL_OUT")
	if dir == "" {
		t.Skip("set ORACLE_FULL_OUT to the ORACLE_FULL_RULES=1 JSONL directory")
	}
	mb, err := os.ReadFile(filepath.Join(workspaceRoot(t), "compiler-v2", "grammar", "fc.grammar.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Rules []string `json:"rules"`
	}
	if err := json.Unmarshal(mb, &spec); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	matches, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("no full JSONL in %s: %v", dir, err)
	}
	for _, p := range matches {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			var row struct {
				Rules []string `json:"rules"`
			}
			if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
				t.Fatal(err)
			}
			for _, r := range row.Rules {
				seen[r] = true
			}
		}
		if err := sc.Err(); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	var missing []string
	for _, r := range spec.Rules {
		if !seen[r] {
			missing = append(missing, r)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("rule coverage %d/%d, missing %v", len(spec.Rules)-len(missing), len(spec.Rules), missing)
	}
	t.Logf("rule coverage %d/%d", len(spec.Rules), len(spec.Rules))
}
