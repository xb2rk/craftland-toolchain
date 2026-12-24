package loader

import (
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/generation"
)

func TestEditorSnapshotSemanticDigestIgnoresRawFileHashes(t *testing.T) {
	ctx := &generation.Context{Symbol: generation.SymbolIdentity{Seed: 100017, Stable: "stable:a", Volatile: "generation:a"}, ProfileHash: "p", RegistryHash: "r"}
	e := &EditorSnapshot{
		Profile:   ctx,
		Contract:  EmitterContract{TupleAssembly: true},
		Prefix:    []byte("abc"),
		Files:     map[string]string{"EditorGenSymbol.json": "raw1", "EditorGenLib.fcc": "raw2"},
		Types:     map[string]uint64{"int": 1},
		Reserved:  map[uint64]bool{1: true},
		Props:     map[uint64]EditorProperty{},
		Enums:     map[string]map[string]alloc.EnumValue{},
		EnumBases: map[string]string{}, EnumStorage: map[string]uint64{}, EnumTypes: map[uint64]string{},
		Components: map[string]uint64{}, Events: map[string]ListenerSignature{}, Graphs: map[string]EditorGraph{}, GraphIDs: map[string]EditorGraph{},
		DeclarationFiles: nil,
	}
	d1, err := e.SemanticDigest()
	if err != nil {
		t.Fatal(err)
	}
	if d1 == "" {
		t.Fatal("empty digest")
	}

	e2 := *e
	e2.Files = map[string]string{"EditorGenSymbol.json": "DIFFERENT", "EditorGenLib.fcc": "DIFFERENT2"}
	d2, err := e2.SemanticDigest()
	if err != nil {
		t.Fatal(err)
	}
	if d1 != d2 {
		t.Fatalf("semantic digest must ignore raw file hashes: %s vs %s", d1, d2)
	}

	e3 := *e
	e3.Types = map[string]uint64{"int": 2}
	d3, err := e3.SemanticDigest()
	if err != nil {
		t.Fatal(err)
	}
	if d1 == d3 {
		t.Fatalf("semantic digest must change when semantic content changes")
	}
}
