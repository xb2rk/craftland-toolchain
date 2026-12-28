package sema

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/toolchain"
)

// TestRefCoverageCorpus is the increment-4 gate: every value-position
// Ident/Member/Call node visited by the checker must carry a Ref.
// Missing entries are legitimate only when listed in knownRefMissing
// (documented exceptions with reasons). Skipped when env is unset.
func TestRefCoverageCorpus(t *testing.T) {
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
	res := CheckWithResult(gen, project)
	byKind := map[string]int{}
	first := map[string]string{}
	for _, m := range res.RefMissing {
		kind := m[strings.LastIndex(m, " ")+1:]
		byKind[kind]++
		if _, ok := first[kind]; !ok {
			first[kind] = m
		}
	}
	for kind, c := range byKind {
		t.Logf("ref missing %s x%d first=%s", kind, c, first[kind])
	}
	unknown := 0
	for _, m := range res.RefMissing {
		if !knownRefMissing(m) {
			unknown++
		}
	}
	t.Logf("refs=%d missing=%d unknown=%d diags=%d", len(res.Refs), len(res.RefMissing), unknown, len(res.Diagnostics))
	if unknown > 0 {
		t.Fatalf("%d value nodes without Ref (see log); fix recording or document exception", unknown)
	}
}

// knownRefMissing reports whether a missing-Ref entry is a documented
// exception. Entries are "path:line:col *ast.Kind" strings.
func knownRefMissing(entry string) bool {
	return false
}
