package oracle

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/session"
	"craftland/compiler-v2.5/internal/source"
	"craftland/compiler-v2.5/internal/toolchain"
)

func TestStockVsV25Smoke(t *testing.T) {
	root := os.Getenv("FC_RELEASE_ROOT")
	projRoot := os.Getenv("FC_PROJECT_ROOT")
	editorRoot := os.Getenv("FC_EDITOR_ROOT")
	if root == "" || projRoot == "" || editorRoot == "" {
		t.Skip("FC_RELEASE_ROOT/FC_PROJECT_ROOT/FC_EDITOR_ROOT not set")
	}
	exe := filepath.Join(root, "fccompile.exe")
	if _, err := os.Stat(exe); err != nil {
		t.Fatalf("stock fccompile: %v", err)
	}
	projectDir := filepath.Dir(projRoot) // Assets -> project root
	relEditor, err := filepath.Rel(projectDir, editorRoot)
	if err != nil { relEditor = editorRoot }
	relSymbol := filepath.Join(relEditor, "EditorGenSymbol.json")
	outDir := t.TempDir()
	cmd := exec.Command(exe, "-i", "Assets", "-o", outDir, "-e", relEditor, "-s", relSymbol)
	cmd.Dir = projectDir
	b, err := cmd.CombinedOutput()
	t.Logf("stock exit err=%v", err)
	t.Logf("stock output (tail): %s", tail(string(b), 1200))

	fsys := os.DirFS(root)
	const pin = "655E0099AD23AD1131EC72F846E4D4797BC2848196A2F93FB40A0ACD8E1898BA"
	mirror, _, err := toolchain.LoadMirror(fsys, "BuiltinSymbol.json", pin)
	if err != nil { t.Fatalf("mirror: %v", err) }
	libs, err := toolchain.LoadLibSources(fsys, ".", nil)
	if err != nil { t.Fatalf("libs: %v", err) }
	efsys := os.DirFS(editorRoot)
	editorLibs, err := toolchain.LoadEditorSources(efsys, ".", nil)
	if err != nil { t.Fatalf("editor libs: %v", err) }
	stable, _, _, err := toolchain.LoadEditorFingerprint(efsys, "EditorGenSymbol.json")
	if err != nil { t.Fatalf("editor fp: %v", err) }
	editorMirror, _, err := toolchain.LoadEditorMirror(efsys, "EditorGenSymbol.json", "")
	if err != nil { t.Fatalf("editor mirror: %v", err) }
	gen := toolchain.NewGenerationFull("real", nil, mirror, libs, editorLibs, stable, editorMirror)

	var paths []string
	_ = filepath.WalkDir(projRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() { return err }
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".fcg" && ext != ".fcc" { return nil }
		rel, err := filepath.Rel(projRoot, p)
		if err != nil { return err }
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	snap, err := source.ReadSnapshot(os.DirFS(projRoot), paths)
	if err != nil { t.Fatalf("snapshot: %v", err) }
	res, serr := session.Compile(context.Background(), gen, snap, session.Options{})
	t.Logf("v2.5 compile err=%v diags=%d graphs=%d blobs=%d", serr, len(res.Diagnostics), len(res.Graphs), len(res.Blobs))
	byPhase := map[string]int{}
	byRule := map[string]int{}
	byMsg := map[string]int{}
	firstSpan := map[string]contract.Span{}
	for _, d := range res.Diagnostics {
		byPhase[string(d.Phase)]++
		byRule[string(d.Rule)]++
		byMsg[d.Message]++
		if _, ok := firstSpan[d.Message]; !ok {
			firstSpan[d.Message] = d.Span
		}
	}
	t.Logf("v2.5 diags by phase=%v", byPhase)
	t.Logf("v2.5 diags by rule=%v", byRule)
	type kv struct{ k string; v int }
	var msgs []kv
	for k, v := range byMsg { msgs = append(msgs, kv{k: k, v: v}) }
	for i := 0; i < len(msgs); i++ {
		for j := i + 1; j < len(msgs); j++ {
			if msgs[j].v > msgs[i].v { msgs[i], msgs[j] = msgs[j], msgs[i] }
		}
	}
	for i, m := range msgs {
		if i >= 15 { break }
		t.Logf("diag msg: %d x %s @ %s:%d:%d", m.v, m.k, firstSpan[m.k].Path, firstSpan[m.k].StartLine, firstSpan[m.k].StartCol)
	}
	// no hard fail: harness is evidence for P7 gap; stock result logged
	_ = outDir
}

func tail(s string, n int) string { if len(s) <= n { return s }; return s[len(s)-n:] }

