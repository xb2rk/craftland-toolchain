package parser

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler2/internal/source"
)

// BenchmarkParseRealProject parses every source of FC_TEST_PROJECT
// from an already-loaded source.Manager (disk reads excluded), so
// the frontend cost is isolated. Baseline recorded in
// docs/perf-baseline.md during V2 bring-up.
func BenchmarkParseRealProject(b *testing.B) {
	project := os.Getenv("FC_TEST_PROJECT")
	if project == "" {
		b.Skip("set FC_TEST_PROJECT")
	}
	assetsDir := filepath.Join(project, "Assets")
	egenDir := os.Getenv("FC_TEST_EDITORGEN")
	if egenDir == "" {
		egenDir = filepath.Join(project, "Temp", "UGCLanguage", "editorGen")
	}
	// Manager needs an EditorGen dir; fall back to Assets when the
	// project has none generated (parse benchmark only needs assets).
	if _, err := os.Stat(egenDir); err != nil {
		egenDir = assetsDir
	}
	mgr, err := source.Load(b.Context(), assetsDir, egenDir)
	if err != nil {
		b.Fatal(err)
	}
	files := mgr.AssetsFiles()
	if len(files) == 0 {
		b.Skip("no assets files")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, f := range files {
			if _, diags := Parse(f.Path, string(f.Bytes)); len(diags) != 0 {
				b.Fatalf("%s: %v", f.Path, diags[:1])
			}
		}
	}
}
