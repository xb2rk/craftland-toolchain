package ob56

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDecodeRealGraphEnvelope_StockLib(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "conformance", "testdata", "mini.stock.Lib.fcg.bin"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := DecodeRealGraphEnvelope(b)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if g.GraphID != "u61z4Fw9Li9Bc3NldHMvTGliLmZjZw==" {
		t.Fatalf("graph id=%q", g.GraphID)
	}
	if g.Name != "Lib" || g.F6 != 21 {
		t.Fatalf("name=%q f6=%d", g.Name, g.F6)
	}
	if len(g.Nodes) != 3 {
		t.Fatalf("nodes=%d", len(g.Nodes))
	}
	if g.Nodes[0].Name != "Count" || g.Nodes[1].Name != "GetCount" || g.Nodes[2].Name != "SetCount" {
		t.Fatalf("node names: %+v", g.Nodes)
	}
}

func TestEncodeDecodeRealGraphEnvelope_ConfirmedStructureRoundtrip(t *testing.T) {
	// Fact-backed confirmed structure only (unknown inner node fields are not fabricated).
	g := RealGraph{
		GraphID: "gid",
		Name:    "Lib",
		F6:      21,
		Nodes: []RealNode{
			{Span: "./Assets/Lib.fcg:4:2", Name: "Count", F3: 3},
			{Span: "./Assets/Lib.fcg:6:7", Name: "GetCount", F3: 1011},
		},
	}
	b, err := EncodeRealGraphEnvelope(g)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	got, err := DecodeRealGraphEnvelope(b)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.GraphID != g.GraphID || got.Name != g.Name || got.F6 != g.F6 {
		t.Fatalf("header mismatch: %+v", got)
	}
	if len(got.Nodes) != len(g.Nodes) {
		t.Fatalf("nodes=%d want %d", len(got.Nodes), len(g.Nodes))
	}
	for i := range g.Nodes {
		if got.Nodes[i] != g.Nodes[i] {
			t.Fatalf("node %d: got %+v want %+v", i, got.Nodes[i], g.Nodes[i])
		}
	}

	// Determinism: same input => same bytes.
	b2, err := EncodeRealGraphEnvelope(g)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != string(b2) {
		t.Fatalf("non-deterministic encoding")
	}
}
