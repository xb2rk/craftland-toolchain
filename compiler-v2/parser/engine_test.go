package parser

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
)

func repoRoot(t testing.TB) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func parseFile(t testing.TB, path string) (int, []contract.Diagnostic) {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, diags := Parse(src, 1)
	return len(f.Decls), diags
}

func TestMatrixAuthoredParsesClean(t *testing.T) {
	root := repoRoot(t)
	dir := filepath.Join(root, "compiler-v2", "parser", "testdata", "matrix")
	manifestBytes, err := os.ReadFile(filepath.Join(root, "compiler-v2", "parser", "testdata", "matrix-manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Roots []struct {
			ID    string `json:"id"`
			Files int    `json:"files"`
		} `json:"roots"`
	}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	want := -1
	for _, r := range manifest.Roots {
		if r.ID == "compiler-v2.authored" {
			want = r.Files
			break
		}
	}
	matches, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil || want < 0 || len(matches) != want {
		t.Fatalf("matrix fixtures = %d err %v, want %d (from matrix-manifest.json)", len(matches), err, want)
	}
	for _, path := range matches {
		_, diags := parseFile(t, path)
		if len(diags) != 0 {
			t.Errorf("%s: %d diagnostics, first: %+v", filepath.Base(path), len(diags), diags[0])
		}
	}
}

// TestMatrixAcceptAgainstOracle gates the parser against the frozen expected
// matrix produced by lab/grammar-oracle/run.sh (never uses corpus as debugger).
func TestMatrixAcceptAgainstOracle(t *testing.T) {
	jsonl := os.Getenv("ORACLE_OUT")
	if jsonl == "" {
		t.Skip("set ORACLE_OUT from lab/grammar-oracle/run.sh")
	}
	root := os.Getenv("ORACLE_ROOT")
	if root == "" {
		t.Skip("set ORACLE_ROOT matching ORACLE_OUT")
	}
	f, err := os.Open(jsonl)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	checked, mismatches := 0, 0
	for sc.Scan() {
		var row struct {
			Path   string `json:"path"`
			Accept bool   `json:"accept"`
		}
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
		_, diags := parseFile(t, filepath.Join(root, filepath.FromSlash(row.Path)))
		checked++
		if (len(diags) == 0) != row.Accept {
			mismatches++
			if mismatches <= 300 {
				t.Errorf("oracle mismatch %s: expected accept=%v, parser diags=%+v", row.Path, row.Accept, diags[0])
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("matrix checked %d files, mismatches=%d", checked, mismatches)
	if checked == 0 || mismatches > 0 {
		t.Fatalf("matrix gate failed: checked=%d mismatches=%d", checked, mismatches)
	}
}

func TestDecoratorsAndModifiersInTypedAST(t *testing.T) {
	src := []byte(`[platform_server]
[accept int, float]
partial enum E {
  [deprecated] A = 1
}
abstract component C {
  [readonly] X int = 0
}
`)
	f, diags := Parse(src, 1)
	if len(diags) != 0 || len(f.Decls) != 2 {
		t.Fatalf("parse failed: diags=%+v decls=%d", diags, len(f.Decls))
	}
	enum, ok := f.Decls[0].(*ast.EnumDecl)
	if !ok || !enum.Partial || len(enum.Decorators) != 2 || len(enum.Decorators[1].Args) != 2 {
		t.Fatalf("enum decorators/partial lost: %+v", f.Decls[0])
	}
	if len(enum.Members) != 1 || len(enum.Members[0].Decorators) != 1 || enum.Members[0].Decorators[0].Name != "deprecated" {
		t.Fatalf("enum member decorator lost: %+v", enum.Members)
	}
	comp, ok := f.Decls[1].(*ast.ComponentDecl)
	if !ok || !comp.Abstract || len(comp.Fields) != 1 || len(comp.Fields[0].Decorators) != 1 || comp.Fields[0].Decorators[0].Name != "readonly" {
		t.Fatalf("component/field decorators or abstract lost: %+v", f.Decls[1])
	}
}

func TestParserRejectsMalformedWithStructuredSpan(t *testing.T) {
	for _, src := range []string{"\xEF\xBB\xBFgraph A {}", `var s = "unterminated`, "graph A { func F( { }"} {
		_, diags := Parse([]byte(src), 9)
		if len(diags) == 0 {
			t.Fatalf("malformed accepted: %q", src)
		}
		for _, d := range diags {
			if !d.Rule.IsKnown() || d.Span.File != 9 || d.Span.Start > d.Span.End {
				t.Fatalf("invalid diag: %+v", d)
			}
		}
	}
}

func BenchmarkParseRealProject(b *testing.B) {
	assets := filepath.Join(repoRoot(b), "..", "..", "Craftland Studio", "Projects", "PlantsVsZombiesFCC", "Assets")
	var inputs [][]byte
	err := filepath.WalkDir(assets, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".fcg" && ext != ".fcc" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err == nil {
			inputs = append(inputs, data)
		}
		return nil
	})
	if err != nil {
		b.Skip(err)
	}
	if len(inputs) == 0 {
		b.Skip("no PVZ sources")
	}
	engine, err := Default()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, src := range inputs {
			_, _ = engine.Parse(src, 1)
		}
	}
}

func FuzzParser(f *testing.F) {
	for _, seed := range []string{
		"graph A {}", "var x int = 1\n", "if a < b {}", "List<int>{1,2}",
		"func F(a int) int { return a }", "\"\n\"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		_, _ = Parse([]byte(src), 1)
	})
}
