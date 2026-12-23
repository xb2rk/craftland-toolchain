package bind_test

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/bind"
	"craftland/compiler2/internal/config"
	"craftland/compiler2/internal/parser"
	"craftland/compiler2/internal/source"
	"craftland/compiler2/internal/toolchain"
)

func BenchmarkBindSynthetic(b *testing.B) {
	gen := manualGeneration(b)
	files := parseFiles(b, map[string]string{
		"Probe.fcg": `
import "StdLibrary.fcc" as StdLibrary
static graph Probe {
  Count int = 0
  Items List<Map<string,int>>
  func Inc(x int) int {
    var items = List<Map<string,int>>{}
    if x > 0 {
      Count = x
    }
    return Count
  }
}
`,
	})
	if _, err := bind.BindProject(gen, files, 4); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := bind.BindProject(gen, files, 4); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkBindRealProject binds every graph in FC_TEST_PROJECT
// against the pinned stock toolchain (FC_TEST_COMPILER). Setup
// (toolchain harvest + project parse) is outside the timer.
func BenchmarkBindRealProject(b *testing.B) {
	files, gen, ok := loadRealProject(b)
	if !ok {
		return
	}
	if _, err := bind.BindProject(gen, files, 4); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := bind.BindProject(gen, files, 4); err != nil {
			b.Fatal(err)
		}
	}
}

// TestBindRealProjectSmoke is gated: it proves the binder survives a
// whole real project without panicking and produces graph IR. It
// does not yet require zero diagnostics — bind semantics are still
// being hardened against stock behaviour in V3/V4.
func TestBindRealProjectSmoke(t *testing.T) {
	files, gen, ok := loadRealProject(t)
	if !ok {
		return
	}
	res, err := bind.BindProject(gen, files, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Graphs) == 0 {
		t.Fatal("no graphs bound")
	}
	t.Logf("bound %d graphs, %d diagnostics", len(res.Graphs), len(res.Diagnostics))
	byCode := map[string]int{}
	byMessage := map[string]int{}
	for _, d := range res.Diagnostics {
		byCode[d.Code]++
		byMessage[d.Message]++
	}
	for code, n := range byCode {
		t.Logf("diag-code %s: %d", code, n)
	}
	type msgCount struct {
		msg string
		n   int
		loc string
	}
	firstLoc := map[string]string{}
	for _, d := range res.Diagnostics {
		if _, ok := firstLoc[d.Message]; !ok {
			firstLoc[d.Message] = d.File + ":" + itoa(d.Span.Line)
		}
	}
	var top []msgCount
	for m, n := range byMessage {
		top = append(top, msgCount{msg: m, n: n, loc: firstLoc[m]})
	}
	sort.Slice(top, func(i, j int) bool { return top[i].n > top[j].n })
	for i, mc := range top {
		if i >= 10 {
			break
		}
		t.Logf("diag-msg %d x %s (first at %s)", mc.n, mc.msg, mc.loc)
	}
	for i, d := range res.Diagnostics {
		if i >= 5 {
			break
		}
		t.Logf("diag: %s %s:%d %s", d.Code, d.File, d.Span.Line, d.Message)
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [12]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func loadRealProject(tb testing.TB) ([]*ast.File, *toolchain.Generation, bool) {
	tb.Helper()
	compilerPath := os.Getenv("FC_TEST_COMPILER")
	project := os.Getenv("FC_TEST_PROJECT")
	if compilerPath == "" || project == "" {
		tb.Skip("set FC_TEST_COMPILER and FC_TEST_PROJECT")
	}
	egenDir := os.Getenv("FC_TEST_EDITORGEN")
	if egenDir == "" {
		egenDir = filepath.Join(project, "Temp", "UGCLanguage", "editorGen")
	}
	if _, err := os.Stat(filepath.Join(egenDir, "EditorGenSymbol.json")); err != nil {
		tb.Skip("project EditorGen not generated")
	}
	assetsDir := filepath.Join(project, "Assets")
	mgr, err := source.Load(context.Background(), assetsDir, egenDir)
	if err != nil {
		tb.Fatal(err)
	}
	cfg := config.Config{
		ProjectRoot:  project,
		AssetsDir:    assetsDir,
		EditorGenDir: egenDir,
		CompilerPath: compilerPath,
		ToolchainDir: filepath.Dir(compilerPath),
		Workers:      4,
	}
	gen, err := toolchain.Load(context.Background(), toolchain.Options{Cfg: cfg, Sources: mgr, Workers: 4})
	if err != nil {
		tb.Fatal(err)
	}
	var files []*ast.File
	for _, f := range mgr.AssetsFiles() {
		parsed, diags := parser.Parse(f.Path, string(f.Bytes))
		if len(diags) != 0 {
			tb.Fatalf("parse %s: %v", f.Path, diags[:1])
		}
		files = append(files, parsed)
	}
	if len(files) == 0 {
		tb.Skip("no assets files")
	}
	return files, gen, true
}
