package emit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/emit"
	"craftland/compiler-v3/internal/lower"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/toolchain"
)

// loadRealProject mirrors the sema/lower corpus loaders.
func loadRealProject(t *testing.T) (*toolchain.Generation, []source.File) {
	t.Helper()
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
	return gen, project
}

func emitRealProject(t *testing.T) emit.Result {
	t.Helper()
	gen, project := loadRealProject(t)
	res := sema.CheckWithResult(gen, project)
	lowered, ldiags := lower.LowerProject(res)
	if len(ldiags) != 0 {
		t.Fatalf("lower diags: %+v", ldiags[:min(3, len(ldiags))])
	}
	return emit.EmitProject(lowered, res.Index, gen, sema.Allocate(res.Index, gen))
}

// TestEmitCorpus is the increment-6 coverage gate: emit the full
// stock-accepted corpus with zero emit.unsupported diagnostics.
func TestEmitCorpus(t *testing.T) {
	out := emitRealProject(t)
	// Known exception: >uint64 BigFloat mantissa literals overflow
	// the wire carrier in V1 too (bigFloatLiteralValue returns nil);
	// counted separately, never silently dropped elsewhere.
	known := 0
	filtered := out.Diagnostics[:0]
	for _, d := range out.Diagnostics {
		if strings.Contains(d.Message, "mantissa overflow") {
			known++
			continue
		}
		filtered = append(filtered, d)
	}
	if known > 0 {
		t.Logf("known exceptions (BigFloat mantissa overflow): %d", known)
	}
	out.Diagnostics = filtered
	byMsg := map[string]int{}
	first := map[string]string{}
	for _, d := range out.Diagnostics {
		key := d.Message
		if i := strings.Index(key, " ("); i > 0 {
			key = key[:i]
		}
		byMsg[key]++
		if _, ok := first[key]; !ok {
			first[key] = d.Span.Path + ":" + d.Message
		}
	}
	for k, c := range byMsg {
		t.Logf("emit unsupported x%d %s first=%s", c, k, first[k])
	}
	for i, d := range out.Diagnostics {
		if i >= 3 {
			break
		}
		t.Logf("diag[%d] %s:%d:%d %s", i, d.Span.Path, d.Span.StartLine, d.Span.StartCol, d.Message)
	}
	t.Logf("graphs=%d diags=%d", len(out.Graphs), len(out.Diagnostics))
	if len(out.Diagnostics) != 0 {
		t.Fatalf("%d emit diagnostics (see log)", len(out.Diagnostics))
	}
}
