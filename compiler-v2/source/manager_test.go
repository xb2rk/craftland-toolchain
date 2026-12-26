package source

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"craftland/compiler-v2/contract"
)

type countingReader struct {
	mu     sync.Mutex
	counts map[string]int
}

func (c *countingReader) read(path string) ([]byte, error) {
	c.mu.Lock()
	c.counts[filepath.Clean(path)]++
	c.mu.Unlock()
	return os.ReadFile(path)
}

func (c *countingReader) count(path string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[filepath.Clean(path)]
}

func writeFixture(t *testing.T, root, rel, content string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestManagerReadsEachFileOnce(t *testing.T) {
	root := t.TempDir()
	assets := filepath.Join(root, "Assets")
	editor := filepath.Join(root, "EditorGen")
	a := writeFixture(t, assets, "Scripts/Main.fcg", "graph Main {}")
	b := writeFixture(t, editor, "EditorGenSymbol.json", "{}")
	cr := &countingReader{counts: map[string]int{}}
	m, err := load(context.Background(), Options{AssetsDir: assets, EditorGenDir: editor, Workers: 4}, cr.read)
	if err != nil {
		t.Fatal(err)
	}
	if cr.count(a) != 1 || cr.count(b) != 1 {
		t.Fatalf("reads = %d/%d, want 1/1", cr.count(a), cr.count(b))
	}
	got, ok := m.Get("Scripts/Main.fcg")
	if !ok || string(got.Bytes) != "graph Main {}" || got.Kind != KindAsset {
		t.Fatalf("unexpected asset: %+v ok=%v", got, ok)
	}
	eg, ok := m.Get("EditorGenSymbol.json")
	if !ok || eg.Kind != KindEditorGen {
		t.Fatalf("unexpected editorGen: %+v ok=%v", eg, ok)
	}
}

func TestManagerCaseFoldLookup(t *testing.T) {
	root := t.TempDir()
	assets := filepath.Join(root, "Assets")
	writeFixture(t, assets, "Scripts/Player.fcg", "graph Player {}")
	m, err := Load(context.Background(), Options{AssetsDir: assets, Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Get("scripts\\player.FCG"); !ok {
		t.Fatal("case-fold/separator lookup failed")
	}
}

func TestManagerFingerprintChangesOnSameSizeMtime(t *testing.T) {
	root := t.TempDir()
	assets := filepath.Join(root, "Assets")
	path := writeFixture(t, assets, "Main.fcg", "aaa")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	m1, err := Load(context.Background(), Options{AssetsDir: assets, Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("bbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(path, info.ModTime(), info.ModTime())
	m2, err := Load(context.Background(), Options{AssetsDir: assets, Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	if m1.Fingerprint() == m2.Fingerprint() {
		t.Fatal("fingerprint unchanged despite same-size/same-mtime content change")
	}
}

func TestManagerWorkersProduceSameOrder(t *testing.T) {
	root := t.TempDir()
	assets := filepath.Join(root, "Assets")
	for _, name := range []string{"z.fcg", "a.fcg", "m.fcg", "b/c.fcg"} {
		writeFixture(t, assets, name, name)
	}
	var want contract.Hash256
	for _, workers := range []int{1, 4, 8} {
		m, err := Load(context.Background(), Options{AssetsDir: assets, Workers: workers})
		if err != nil {
			t.Fatal(err)
		}
		if workers == 1 {
			want = m.Fingerprint()
			continue
		}
		if m.Fingerprint() != want {
			t.Fatalf("workers=%d produced different fingerprint", workers)
		}
	}
}

func TestManagerMissingDirFailsClosed(t *testing.T) {
	_, err := Load(context.Background(), Options{AssetsDir: filepath.Join(t.TempDir(), "missing"), Workers: 1})
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing dir error, got %v", err)
	}
	_ = strings.TrimSpace
}
