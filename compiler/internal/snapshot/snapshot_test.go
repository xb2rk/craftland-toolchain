package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestScanFilesNormalizesEditorGenSymbolRegistrationSuffix(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("EditorGenLib.fcc", "payload")
	write("EditorGenSymbol.json", `{"reg":"EDITOR_GEN_RESOURCE_REGISTERATION_IDabc123","NameSpace":{"Name":"N","ID":1,"UIDSeed":100000}}`)

	filesA, err := scanFiles(context.Background(), root, func(string) bool { return true }, normalizeEditorGenSymbol)
	if err != nil {
		t.Fatal(err)
	}

	write("EditorGenSymbol.json", `{"reg":"EDITOR_GEN_RESOURCE_REGISTERATION_IDxyz999","NameSpace":{"Name":"N","ID":1,"UIDSeed":100000}}`)
	filesB, err := scanFiles(context.Background(), root, func(string) bool { return true }, normalizeEditorGenSymbol)
	if err != nil {
		t.Fatal(err)
	}

	if len(filesA) != len(filesB) {
		t.Fatalf("len mismatch: %d %d", len(filesA), len(filesB))
	}
	for i := range filesA {
		if filesA[i] != filesB[i] {
			t.Fatalf("file %d differs: %+v != %+v", i, filesA[i], filesB[i])
		}
	}
}

func TestScanFilesKeepsOtherEditorGenBytesRaw(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "EditorGenLib.fcc"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := scanFiles(context.Background(), root, func(string) bool { return true }, normalizeEditorGenSymbol)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "EditorGenLib.fcc"), []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := scanFiles(context.Background(), root, func(string) bool { return true }, normalizeEditorGenSymbol)
	if err != nil {
		t.Fatal(err)
	}
	if a[0].SHA256 == b[0].SHA256 {
		t.Fatalf("raw .fcc change must change digest: %+v", a[0])
	}
}
