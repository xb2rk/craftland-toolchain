package compiler

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"craftland/compiler/contract"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/incremental"
	"craftland/compiler/internal/syntax"
	"craftland/compiler/internal/testenv"
)

func TestProjectFullAndIncrementalAcrossWorkers(t *testing.T) {
	project := os.Getenv("FC_TEST_PROJECT")
	if project == "" {
		t.Skip("set FC_TEST_PROJECT to run the full and incremental project matrix")
	}
	compilerPath, toolchainDir := testToolchain(t)
	assets := filepath.Join(project, "Assets")
	editorGen := os.Getenv("FC_TEST_EDITORGEN")
	if editorGen == "" {
		editorGen = filepath.Join(project, "Temp", "UGCLanguage", "editorGen")
	}
	work := testenv.StageProjectSources(t, assets, editorGen)
	editorGen = filepath.Join(work, "EditorGen")
	assets = filepath.Join(work, "Assets")
	before := loadInputsAt(t, work, editorGen, compilerPath, toolchainDir)
	baseCache := t.TempDir()
	compile := func(t *testing.T, in contract.PreparedInputs, workers int, cacheDir, label string) (contract.VerifiedBundle, incremental.GraphStats) {
		t.Helper()
		b := NewBackend()
		if cacheDir != "" {
			b.graphCache = incremental.OpenGraphCache(incremental.OpenParseCache(cacheDir))
		}
		start := time.Now()
		bundle, err := b.Compile(context.Background(), in, contract.CompileOptions{Workers: workers, ParseCacheDir: cacheDir})
		if err != nil {
			t.Fatalf("%s workers=%d: %v (%+v)", label, workers, err, bundle.Diagnostics)
		}
		stats := b.graphCache.Stats()
		t.Logf("%s workers=%d files=%d elapsed=%s L2=%+v", label, workers, len(bundle.Files), time.Since(start).Round(time.Millisecond), stats)
		return bundle, stats
	}
	base, _ := compile(t, before, 1, "", "baseline full")
	cold, stats := compile(t, before, 4, baseCache, "baseline cold")
	l2AssertBundlesEqual(t, cold, base)
	if stats.Hits != 0 || stats.Stores < 2 || stats.Misses != stats.Stores {
		t.Fatalf("cold cache did not populate graph Entries: %+v", stats)
	}
	graphCount := stats.Stores
	for _, workers := range []int{1, 2, 4, 8} {
		got, hit := compile(t, before, workers, baseCache, "baseline warm")
		l2AssertBundlesEqual(t, got, base)
		if hit.Hits != graphCount || hit.Misses != 0 || hit.Stores != 0 || hit.Corrupt != 0 {
			t.Fatalf("workers=%d warm cache did not reuse every graph: %+v", workers, hit)
		}
	}
	edited := insertProjectLogicProbe(t, assets)
	t.Logf("logic edit in %s", edited)
	after := loadInputsAt(t, work, editorGen, compilerPath, toolchainDir)
	var fullReference contract.VerifiedBundle
	for _, workers := range []int{1, 2, 4, 8} {
		t.Run(fmt.Sprintf("workers-%d", workers), func(t *testing.T) {
			cacheDir := t.TempDir()
			if err := copyDir(baseCache, cacheDir); err != nil {
				t.Fatal(err)
			}
			want, _ := compile(t, after, workers, "", "edited full")
			got, hit := compile(t, after, workers, cacheDir, "edited incremental")
			l2AssertBundlesEqual(t, got, want)
			if hit.Hits != graphCount-1 || hit.Misses != 1 || hit.Stores != 1 || hit.Corrupt != 0 {
				t.Fatalf("logic edit did not replace exactly one graph: %+v", hit)
			}
			manifest, err := emit.ParseScriptManifest(want.Files[emit.ScriptManifestFileName])
			if err != nil {
				t.Fatal(err)
			}
			var graphID string
			for id, path := range manifest.GraphID2Path {
				if emit.SourceKeyFromDisplay(path) == edited {
					graphID = id
					break
				}
			}
			if graphID == "" || bytes.Equal(want.Files[graphID], base.Files[graphID]) {
				t.Fatal("logic edit did not change the emitted graph bytes")
			}
			if fullReference.Files == nil {
				fullReference = want
			} else {
				l2AssertBundlesEqual(t, want, fullReference)
			}
		})
	}
}

// Change only a function body and preserve the source positions of later
// declarations so the edit exercises the graph cache, not interface invalidation.
func insertProjectLogicProbe(t *testing.T, assets string) string {
	t.Helper()
	const local = "__OB56ProjectCacheProbe"
	var edited string
	err := filepath.WalkDir(assets, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".fcg" {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil || bytes.Contains(data, []byte(local)) {
			return err
		}
		tree, errs := parseSourceTree(string(data))
		if errs != 0 {
			return nil
		}
		graph := tree.FindChild(syntax.KindGraphFile).FindChild(syntax.KindGraphDecl)
		elements := graph.FindChild(syntax.KindGraphBlock).FindChild(syntax.KindGraphElementList)
		lines := strings.Split(string(data), "\n")
		for _, fn := range elements.FindChildren(syntax.KindFuncDecl) {
			open := fn.FindChild(syntax.KindCodeBlock).FirstToken()
			if open == nil || open.Tok != "{" {
				continue
			}
			line := []rune(lines[open.Line-1])
			col := open.Col + 1
			if col > len(line) || strings.TrimSpace(string(line[col:])) != "" {
				continue
			}
			lines[open.Line-1] = string(line[:col]) + " var " + local + " int = 7;" + string(line[col:])
			if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
				return err
			}
			rel, err := filepath.Rel(assets, path)
			if err != nil {
				return err
			}
			edited = filepath.ToSlash(rel)
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if edited == "" {
		t.Fatal("no function body available for a logic-only edit")
	}
	return edited
}
