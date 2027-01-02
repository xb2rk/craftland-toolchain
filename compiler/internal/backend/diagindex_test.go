package backend_test

import (
	"encoding/json"
	"strings"
	"testing"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/source"
)

// TestSymbolIndexExport: with WantIndex, a compile yields
// the registry symbol index (mainSrc declares graph Main
// with func Bump) and RenderSymbolIndexJSON emits the
// pinned v1 shape with 0-based LSP line/column.
func TestSymbolIndexExport(t *testing.T) {
	files := []source.File{{Path: "Assets/Main.fcg", Bytes: []byte(mainSrc)}}
	vb, err := backend.New().Compile(fakeInputs(files),
		backend.CompileOptions{Manifest: true, WantIndex: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(vb.Index) == 0 {
		t.Fatal("WantIndex produced no index entries")
	}
	var bumpLine int
	found := false
	for _, e := range vb.Index {
		if e.Name == "Bump" && e.Kind == "func" {
			found = true
			bumpLine = e.Line
			if e.Owner != "Main" {
				t.Errorf("Bump owner = %q, want Main", e.Owner)
			}
			if !e.HasResult || e.ParamCount != 0 {
				t.Errorf("Bump signature facts = params %d hasResult %v", e.ParamCount, e.HasResult)
			}
			if !strings.HasSuffix(e.Path, "Assets/Main.fcg") {
				t.Errorf("Bump path = %q", e.Path)
			}
		}
	}
	if !found {
		t.Fatalf("Bump not in index: %+v", vb.Index)
	}
	// mainSrc: func Bump is the 6th line (1-based) -> 5 in LSP.
	if bumpLine != 5 {
		t.Errorf("Bump line = %d, want 5 (0-based)", bumpLine)
	}
	// Default (no WantIndex) stays empty: index is opt-in
	// because it can be large.
	vb2, err := backend.New().Compile(fakeInputs(files), backend.CompileOptions{Manifest: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(vb2.Index) != 0 {
		t.Errorf("index without WantIndex = %d entries, want 0", len(vb2.Index))
	}
	// JSON shape + determinism.
	out := backend.RenderSymbolIndexJSON(vb.Index, "")
	var doc struct {
		Version int `json:"version"`
		Count   int `json:"count"`
		Symbols []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			Kind       string `json:"kind"`
			Owner      string `json:"owner"`
			Path       string `json:"path"`
			Line       int    `json:"line"`
			Column     int    `json:"column"`
			ParamCount int    `json:"paramCount"`
		} `json:"symbols"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if doc.Version != 1 || doc.Count != len(doc.Symbols) || doc.Count == 0 {
		t.Fatalf("doc = version %d count %d symbols %d", doc.Version, doc.Count, len(doc.Symbols))
	}
	if again := backend.RenderSymbolIndexJSON(vb.Index, ""); again != out {
		t.Error("index JSON not deterministic")
	}
}
