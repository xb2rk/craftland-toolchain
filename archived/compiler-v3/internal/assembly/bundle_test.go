package assembly

import (
	"testing"

	"craftland/compiler-v3/internal/wire"
)

func TestMaterialize_DefaultMode_HasManifestAndGraphBlob(t *testing.T) {
	prefix := []byte{0xbb, 0xad, 0x73, 0xe0, 0x5c, 0x3d}
	id := GraphID("./Assets/Graph.fcg", prefix)
	msg := wire.NewMsg(map[int][]any{
		wire.GraphFieldID:   wire.S1(id),
		wire.GraphFieldName: wire.S1("Graph"),
	})
	b, err := Materialize([]GraphFile{{DisplayPath: "./Assets/Graph.fcg", SourcePath: "Graph.fcg", Msg: msg}}, nil, []byte(`{}`), prefix, ModeGraphManifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Files[ManifestName]; !ok {
		t.Fatalf("missing manifest, got %v", b.Names())
	}
	blob, ok := b.Files[id]
	if !ok {
		t.Fatalf("missing graph blob %s, got %v", id, b.Names())
	}
	inner := wire.UnwrapBlob(blob)
	got := wire.DecodeMsg(inner, "Graph")
	if got == nil {
		t.Fatal("decode nil")
	}
	if wire.MsgStr(got, wire.GraphFieldID) != id {
		t.Fatalf("Graph.ID=%q want %q", wire.MsgStr(got, wire.GraphFieldID), id)
	}
	if wire.MsgStr(got, wire.GraphFieldName) != "Graph" {
		t.Fatalf("name=%q", wire.MsgStr(got, wire.GraphFieldName))
	}
}

func TestMaterialize_GraphOnlyMode_NoManifest(t *testing.T) {
	prefix := []byte{0xbb, 0xad, 0x73, 0xe0, 0x5c, 0x3d}
	id := GraphID("./Assets/Graph.fcg", prefix)
	msg := wire.NewMsg(map[int][]any{wire.GraphFieldID: wire.S1(id), wire.GraphFieldName: wire.S1("Graph")})
	b, err := Materialize([]GraphFile{{DisplayPath: "./Assets/Graph.fcg", SourcePath: "Graph.fcg", Msg: msg}}, nil, []byte(`{}`), prefix, ModeGraphOnly)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Files[ManifestName]; ok {
		t.Fatalf("default graph-only must not emit manifest: %v", b.Names())
	}
	if _, ok := b.Files[id]; !ok {
		t.Fatalf("missing blob: %v", b.Names())
	}
}

func TestMaterialize_KeepNameMode_NoManifest_UsesBaseName(t *testing.T) {
	prefix := []byte{0xbb, 0xad, 0x73, 0xe0, 0x5c, 0x3d}
	msg := wire.NewMsg(map[int][]any{wire.GraphFieldName: wire.S1("Graph")})
	b, err := Materialize([]GraphFile{{DisplayPath: "./Assets/Graph.fcg", SourcePath: "Graph.fcg", Msg: msg}}, nil, []byte(`{}`), prefix, ModeKeepName)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Files[ManifestName]; ok {
		t.Fatalf("keep-name mode must not emit manifest: %v", b.Names())
	}
	if _, ok := b.Files["Graph"]; !ok {
		t.Fatalf("expected Graph blob, got %v", b.Names())
	}
	if _, ok := b.Files["Graph.json"]; !ok {
		t.Fatalf("expected Graph.json, got %v", b.Names())
	}
}

func TestMaterialize_MetadataMode_NoManifest_UsesGraphID(t *testing.T) {
	prefix := []byte{0xbb, 0xad, 0x73, 0xe0, 0x5c, 0x3d}
	msg := wire.NewMsg(map[int][]any{wire.GraphFieldName: wire.S1("Graph")})
	b, err := Materialize([]GraphFile{{DisplayPath: "./Assets/Graph.fcg", SourcePath: "Graph.fcg", Msg: msg}}, nil, []byte(`{}`), prefix, ModeMetadata)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Files[ManifestName]; ok {
		t.Fatalf("metadata mode must not emit manifest: %v", b.Names())
	}
	id := GraphID("./Assets/Graph.fcg", prefix)
	if _, ok := b.Files[id]; !ok {
		t.Fatalf("expected id blob %s, got %v", id, b.Names())
	}
}

func TestMaterialize_DuplicateGraphID(t *testing.T) {
	msg := wire.NewMsg(map[int][]any{wire.GraphFieldName: wire.S1("Graph")})
	_, err := Materialize([]GraphFile{
		{DisplayPath: "./Assets/Graph.fcg", SourcePath: "a.fcg", Msg: msg},
		{DisplayPath: "./Assets/Graph.fcg", SourcePath: "b.fcg", Msg: msg},
	}, nil, []byte(`{}`), []byte{1}, ModeGraphManifest)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestMaterialize_KeepNameMode_DuplicateBasenameRejected(t *testing.T) {
	prefix := []byte{1, 2, 3}
	msgA := wire.NewMsg(map[int][]any{wire.GraphFieldName: wire.S1("A")})
	msgB := wire.NewMsg(map[int][]any{wire.GraphFieldName: wire.S1("B")})
	_, err := Materialize([]GraphFile{
		{DisplayPath: "./Assets/one/Main.fcg", SourcePath: "one/Main.fcg", Msg: msgA},
		{DisplayPath: "./Assets/two/Main.fcg", SourcePath: "two/Main.fcg", Msg: msgB},
	}, nil, nil, prefix, ModeKeepName)
	if err == nil {
		t.Fatal("expected duplicate output name error")
	}
}

func TestMaterialize_IncludesAssemblyFCCB(t *testing.T) {
	prefix := []byte{0xbb, 0xad, 0x73, 0xe0, 0x5c, 0x3d}
	graph := wire.NewMsg(map[int][]any{wire.GraphFieldName: wire.S1("Graph")})
	asm := wire.NewMsg(map[int][]any{})
	b, err := Materialize(
		[]GraphFile{{DisplayPath: "./Assets/Graph.fcg", SourcePath: "Graph.fcg", Msg: graph}},
		[]AssemblyFile{{DisplayPath: "./Assets/Decls.fcc", SourcePath: "Decls.fcc", Msg: asm}},
		[]byte(`{}`), prefix, ModeGraphManifest,
	)
	if err != nil {
		t.Fatal(err)
	}
	name := GraphID("./Assets/Decls.fcc", prefix) + ".fccb"
	if _, ok := b.Files[name]; !ok {
		t.Fatalf("missing assembly blob %s, got %v", name, b.Names())
	}
}
