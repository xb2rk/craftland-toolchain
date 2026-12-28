package lower_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/lower"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/toolchain"
)

// TestLowerCorpus is the increment-5 gate: lower the full
// stock-accepted corpus (same env as sema corpus tests) with zero
// lower.unsupported diagnostics. Skipped when env is unset.
func TestLowerCorpus(t *testing.T) {
	root := os.Getenv("FC_RELEASE_ROOT")
	projRoot := os.Getenv("FC_PROJECT_ROOT")
	editorRoot := os.Getenv("FC_EDITOR_ROOT")
	if root == "" || projRoot == "" {
		t.Skip("FC_RELEASE_ROOT/FC_PROJECT_ROOT not set")
	}
	fsys := os.DirFS(root)
	const pin = "655E0099AD23AD1131EC72F846E4D4797BC2848196A2F93FB40A0ACD8E1898BA"
	mirror, _, err := toolchain.LoadMirror(fsys, "BuiltinSymbol.json", pin)
	if err != nil {
		t.Fatal(err)
	}
	libs, err := toolchain.LoadLibSources(fsys, ".", nil)
	if err != nil {
		t.Fatal(err)
	}
	gen := toolchain.NewGenerationFromInputs("real", nil, mirror, libs)
	if editorRoot != "" {
		efsys := os.DirFS(editorRoot)
		editorLibs, err := toolchain.LoadEditorSources(efsys, ".", nil)
		if err != nil {
			t.Fatal(err)
		}
		snap, stable, _, _, err := toolchain.LoadEditorSnapshot(efsys, "EditorGenSymbol.json", "", toolchain.DefaultEditorContract())
		if err != nil {
			t.Fatal(err)
		}
		gen = toolchain.NewGenerationFull("real", nil, mirror, libs, editorLibs, stable, snap)
	}
	var project []source.File
	n := 0
	err = filepath.WalkDir(projRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".fcg" && ext != ".fcc" {
			return nil
		}
		rel, err := filepath.Rel(projRoot, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		n++
		project = append(project, source.File{ID: contract.FileID(n), Path: filepath.ToSlash(rel), Digest: contract.SumSHA256(b), Bytes: b})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	res := sema.CheckWithResult(gen, project)
	files, diags := lower.LowerProject(res)
	byRule := map[contract.RuleID]int{}
	first := map[contract.RuleID]string{}
	for _, d := range diags {
		byRule[d.Rule]++
		if _, ok := first[d.Rule]; !ok {
			first[d.Rule] = d.Span.Path + " " + d.Message
		}
	}
	for rule, c := range byRule {
		t.Logf("lower diag %s x%d first=%s", rule, c, first[rule])
	}
	t.Logf("lowered=%d files=%d semaDiags=%d lowerDiags=%d", len(files), n, len(res.Diagnostics), len(diags))
	if len(diags) != 0 {
		t.Fatalf("%d lower diagnostics (see log)", len(diags))
	}
}
