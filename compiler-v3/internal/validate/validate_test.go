package validate

import (
	"testing"

	"craftland/compiler-v3/internal/assembly"
	"craftland/compiler-v3/internal/wire"
)

func TestBundle_MissingManifest(t *testing.T) {
	r := Bundle(assembly.Bundle{Files: map[string][]byte{}})
	if r.OK() {
		t.Fatal("expected error")
	}
}

func TestBundle_ValidMinimalGraph(t *testing.T) {
	prefix := []byte{0xbb, 0xad, 0x73, 0xe0, 0x5c, 0x3d}
	graph := wire.EncodeMsg(wire.NewMsg(map[int][]any{wire.GraphFieldName: wire.S1("Graph")}), "Graph")
	id := assembly.GraphID("./Assets/Graph.fcg", prefix)
	manifest := []byte(`{"ScriptDepend":{},"ModuleDepend":[],"ForceExportScripts":{},"GraphID2Path":{"` + id + `":"./Assets/Graph.fcg"},"ElementEnumValueIDs":{}}`)
	r := Bundle(assembly.Bundle{Files: map[string][]byte{
		assembly.ManifestName: manifest,
		id:                    wire.WrapBlob(graph),
	}})
	if !r.OK() {
		t.Fatalf("unexpected diags: %+v", r.Diagnostics)
	}
}

func TestBundle_MissingGraphBlob(t *testing.T) {
	id := assembly.GraphID("./Assets/Graph.fcg", []byte{1})
	manifest := []byte(`{"ScriptDepend":{},"ModuleDepend":[],"ForceExportScripts":{},"GraphID2Path":{"` + id + `":"./Assets/Graph.fcg"},"ElementEnumValueIDs":{}}`)
	r := Bundle(assembly.Bundle{Files: map[string][]byte{assembly.ManifestName: manifest}})
	if r.OK() {
		t.Fatal("expected error")
	}
}

func TestBundle_GraphMissingName(t *testing.T) {
	prefix := []byte{1}
	graph := wire.EncodeMsg(wire.NewMsg(map[int][]any{}), "Graph")
	id := assembly.GraphID("./Assets/Graph.fcg", prefix)
	manifest := []byte(`{"ScriptDepend":{},"ModuleDepend":[],"ForceExportScripts":{},"GraphID2Path":{"` + id + `":"./Assets/Graph.fcg"},"ElementEnumValueIDs":{}}`)
	r := Bundle(assembly.Bundle{Files: map[string][]byte{
		assembly.ManifestName: manifest,
		id:                    wire.WrapBlob(graph),
	}})
	if r.OK() {
		t.Fatal("expected error for missing graph name")
	}
}

func TestBundle_InvalidManifestJSON(t *testing.T) {
	r := Bundle(assembly.Bundle{Files: map[string][]byte{assembly.ManifestName: []byte("{")}})
	if r.OK() {
		t.Fatal("expected error")
	}
}

func TestBundle_GraphIDMismatchRejected(t *testing.T) {
	prefix := []byte{1, 2, 3}
	id := assembly.GraphID("./Assets/Graph.fcg", prefix)
	graph := wire.EncodeMsg(wire.NewMsg(map[int][]any{
		wire.GraphFieldID:   wire.S1("wrong-id"),
		wire.GraphFieldName: wire.S1("Graph"),
	}), "Graph")
	manifest := []byte(`{"ScriptDepend":{},"ModuleDepend":[],"ForceExportScripts":{},"GraphID2Path":{"` + id + `":"./Assets/Graph.fcg"},"ElementEnumValueIDs":{}}`)
	r := Bundle(assembly.Bundle{Files: map[string][]byte{
		assembly.ManifestName: manifest,
		id:                    wire.WrapBlob(graph),
	}})
	if r.OK() {
		t.Fatal("expected graph ID mismatch error")
	}
}

func TestBundle_UnreferencedGraphBlobRejected(t *testing.T) {
	prefix := []byte{1, 2, 3}
	id := assembly.GraphID("./Assets/Graph.fcg", prefix)
	graph := wire.EncodeMsg(wire.NewMsg(map[int][]any{wire.GraphFieldName: wire.S1("Graph")}), "Graph")
	manifest := []byte(`{"ScriptDepend":{},"ModuleDepend":[],"ForceExportScripts":{},"GraphID2Path":{"` + id + `":"./Assets/Graph.fcg"},"ElementEnumValueIDs":{}}`)
	r := Bundle(assembly.Bundle{Files: map[string][]byte{
		assembly.ManifestName: manifest,
		id:                    wire.WrapBlob(graph),
		"orphan":              wire.WrapBlob(graph),
	}})
	if r.OK() {
		t.Fatal("expected unreferenced graph blob error")
	}
}
