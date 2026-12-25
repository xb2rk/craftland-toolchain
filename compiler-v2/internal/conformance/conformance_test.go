package conformance_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"craftland/compiler-v2/internal/conformance/compare"
	"craftland/compiler-v2/internal/conformance/corpus"
	"craftland/compiler-v2/internal/conformance/facts"
	"craftland/compiler-v2/internal/conformance/oracle"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	// Walk up from this package dir to the repo root (has go.work).
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.work not found")
		}
		dir = parent
	}
}

func writeMinimalEditorGen(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	symbol := `{"NameSpace":{"Name":"AAAA","UIDSeed":100017},"FileSpaces":[]}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "EditorGenSymbol.json"), []byte(symbol), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "EditorGenLib.fcc"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestM4A_StockOracleRunsMiniFixture(t *testing.T) {
	stock, err := oracle.FindStockCompiler()
	if err != nil {
		t.Fatal(err)
	}
	if stock == "" {
		t.Skip("stock compiler not found")
	}

	root := repoRoot(t)
	fixture, ok := corpus.DefaultMini(root)
	if !ok {
		t.Fatalf("mini fixture not found under repo root %s", root)
	}

	work := t.TempDir()

	realEditorGen := false
	editorGen, err := oracle.FindEditorGen()
	if err != nil {
		t.Fatal(err)
	}
	if editorGen == "" {
		// Fall back to a minimal EditorGen so the harness still exercises stock.
		editorGen = filepath.Join(work, "EditorGenSrc")
		writeMinimalEditorGen(t, editorGen)
		t.Log("using minimal EditorGen (no real EditorGen found)")
	} else {
		realEditorGen = true
		t.Logf("using real EditorGen: %s", editorGen)
	}

	if err := oracle.StageWorkspace(work, fixture.AssetsDir, editorGen); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	run, err := oracle.RunStock(ctx, stock, work)
	if err != nil {
		t.Fatalf("run stock: %v", err)
	}

	// Evidence: stock ran and produced a run record.
	t.Logf("stock=%s exit=%d dur=%s", run.CompilerPath, run.ExitCode, run.Duration)
	t.Logf("stdout=%s", run.Stdout)
	t.Logf("stderr=%s", run.Stderr)

	// With a real EditorGen the mini fixture must compile (this is the harness
	// smoke gate). With a minimal EditorGen we only require that the run was
	// captured, because stock may reject the synthetic EditorGen.
	if realEditorGen && run.ExitCode != 0 {
		t.Fatalf("stock rejected mini with real EditorGen: exit=%d stderr=%s", run.ExitCode, run.Stderr)
	}

	var rep compare.DirReport
	if run.ExitCode == 0 {
		var scanErr error
		rep, scanErr = compare.ScanDir(run.OutputDir)
		if scanErr != nil {
			t.Fatalf("scan output: %v", scanErr)
		}
		if len(rep.Files) == 0 {
			t.Fatal("stock exited 0 but produced no output files")
		}
		t.Logf("output files=%d", len(rep.Files))
		for _, f := range rep.Files {
			t.Logf("  %s size=%d sha256=%s", f.Rel, f.Size, f.SHA256)
		}

		// M4b: parse manifest with typed model and compare stable semantic fields.
		manifestPath := filepath.Join(run.OutputDir, "ScriptManifest.json")
		m, err := compare.LoadManifest(manifestPath)
		if err != nil {
			t.Fatalf("load manifest: %v", err)
		}
		md := compare.CompareManifest(m, m) // sanity: stable self-compare
		if !md.Equal {
			t.Fatalf("manifest self-compare not equal: %+v", md)
		}
		if len(m.GraphID2Path) != 3 {
			t.Fatalf("GraphID2Path count=%d want 3", len(m.GraphID2Path))
		}
		if len(m.ModuleDepend) != 1 || m.ModuleDepend[0] != "StdLibrary" {
			t.Fatalf("ModuleDepend=%v want [StdLibrary]", m.ModuleDepend)
		}
		t.Logf("manifest: graphs=%d moduleDepend=%v", len(m.GraphID2Path), m.ModuleDepend)
	} else {
		t.Logf("stock rejected fixture (exit=%d) — captured as evidence", run.ExitCode)
	}

	// Save run record as fact evidence (local to temp, proves serialization works).
	rec := facts.FactRecord{
		ID:         "F-M4A-001-stock-mini-run",
		Question:   "Can the pinned stock OB56 compiler be invoked by the conformance oracle on the mini fixture and produce a captured run record?",
		Method:     "stock-run",
		Tool:       filepath.Base(run.CompilerPath),
		Budget:     "2m",
		Input:      "compiler/testdata/fixtures/mini + EditorGen",
		Evidence:   "exit=" + itoa(run.ExitCode) + " dur=" + run.Duration.String() + " files=" + itoa(len(rep.Files)),
		Conclusion: "Oracle harness can stage workspace, invoke pinned stock, and capture structured run/output record.",
		RecordedAt: time.Now(),
	}
	factPath := filepath.Join(t.TempDir(), "fact.json")
	if err := facts.SaveJSON(factPath, rec); err != nil {
		t.Fatal(err)
	}
	loaded, err := facts.LoadJSON(factPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ID != rec.ID || loaded.Evidence == "" {
		t.Fatalf("fact roundtrip bad: %+v", loaded)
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
	var buf [20]byte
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
