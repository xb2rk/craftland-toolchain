package toolchain_test

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/toolchain"
)

func verifyDoc(registration, itemValue string) []byte {
	return []byte(`{"NameSpace":{"Name":"QUJD","UIDSeed":7},"FileSpaces":[
		{"Path":"EditorGenLib.fcc","Symbol":{"Graphs":[
			{"ID":"EDITOR_GEN_RESOURCE_REGISTERATION_ID` + registration + `","Name":"Res","Props":[]}
		],"Enums":[
			{"ID":100258,"Name":"EResA","Items":[{"Name":"X","Value":"` + itemValue + `"}]}
		]}}]}`)
}

// TestVerifyEditorDirDrift pins the spawn-time verify guard
// (V1 snapshot.Verify editor scope): a suffix-only reroll
// passes (semantic identity), while enum item changes and
// editor lib file changes are drift.
func TestVerifyEditorDirDrift(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("EditorGenSymbol.json", string(verifyDoc("11111", "x")))
	write("EditorGenLib.fcc", "enum EResA { X = \"x\" }\n")

	snap, stable, _, _, err := toolchain.LoadEditorSnapshot(os.DirFS(dir), "EditorGenSymbol.json", "", toolchain.DefaultEditorContract())
	if err != nil {
		t.Fatal(err)
	}
	libs, err := toolchain.LoadEditorSources(os.DirFS(dir), ".", nil)
	if err != nil {
		t.Fatal(err)
	}
	gen := toolchain.NewGenerationFull("test", nil, nil, libs, stable, snap)
	if err := gen.VerifyEditorDir(dir); err != nil {
		t.Fatalf("fresh generation must verify: %v", err)
	}
	// Suffix-only reroll: semantic identity unchanged.
	write("EditorGenSymbol.json", string(verifyDoc("99999", "x")))
	if err := gen.VerifyEditorDir(dir); err != nil {
		t.Fatalf("suffix-only reroll must pass verify: %v", err)
	}
	// Enum item value change: semantic drift.
	write("EditorGenSymbol.json", string(verifyDoc("99999", "y")))
	if err := gen.VerifyEditorDir(dir); err == nil {
		t.Fatal("enum item drift must fail verify")
	}
	// Editor lib content change: raw file drift.
	write("EditorGenSymbol.json", string(verifyDoc("11111", "x")))
	write("EditorGenLib.fcc", "enum EResA { X = \"z\" }\n")
	if err := gen.VerifyEditorDir(dir); err == nil {
		t.Fatal("editor lib drift must fail verify")
	}
	// No editor tier: verifies clean against any dir.
	empty := &toolchain.Generation{}
	if err := empty.VerifyEditorDir(dir); err != nil {
		t.Fatalf("no-editor generation must verify: %v", err)
	}
}
