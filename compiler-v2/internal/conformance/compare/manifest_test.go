package compare

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAndCompareStockManifest(t *testing.T) {
	p := filepath.Join("..", "testdata", "mini.stock.ScriptManifest.json")
	m, err := LoadManifest(p)
	if err != nil {
		t.Fatal(err)
	}

	// Observed stock manifest shape (M4a captured mini fixture).
	if len(m.GraphID2Path) != 3 {
		t.Fatalf("GraphID2Path=%d want 3", len(m.GraphID2Path))
	}
	paths := values(m.GraphID2Path)
	want := []string{"./Assets/Lib.fcg", "./Assets/Main.fcg", "./Assets/Uses.fcg"}
	if !equalStrings(paths, want) {
		t.Fatalf("paths=%v want %v", paths, want)
	}
	if len(m.ModuleDepend) != 1 || m.ModuleDepend[0] != "StdLibrary" {
		t.Fatalf("ModuleDepend=%v", m.ModuleDepend)
	}

	// Self-compare is equal.
	d := CompareManifest(m, m)
	if !d.Equal {
		t.Fatalf("self compare not equal: %+v", d)
	}

	// A manifest missing a graph path is detected.
	b := m
	b.GraphID2Path = map[string]string{}
	for k, v := range m.GraphID2Path {
		b.GraphID2Path[k] = v
	}
	for k := range b.GraphID2Path {
		delete(b.GraphID2Path, k)
		break
	}
	d2 := CompareManifest(m, b)
	if d2.Equal || len(d2.ExtraGraphPath) == 0 {
		t.Fatalf("expected diff, got %+v", d2)
	}

	// Sanity: file is non-empty and readable as JSON (guard against accidental truncation).
	raw, err := os.ReadFile(p)
	if err != nil || len(raw) == 0 {
		t.Fatalf("raw read: %v len=%d", err, len(raw))
	}
}
