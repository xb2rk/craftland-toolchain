package compare

import (
	"fmt"

	"craftland/compiler-v2/internal/wire"
)

// GraphSummary is a fact-backed, partial semantic view of a stock compiled graph.
// Only fields observed/confirmed by F-M4B-002 are extracted.
// Unknown fields are ignored (not compared) to avoid false mismatches.
type GraphSummary struct {
	GraphID string
	Name    string
	F6      uint64
	Nodes   []NodeSummary
}

type NodeSummary struct {
	Span string // f1
	Name string // f2
	F3   uint64 // f3 varint (semantics pending)
}

// ExtractGraphSummary decodes a stock-compiled graph protobuf (envelope)
// and extracts the observed semantic fields.
// It fails closed on malformed protobuf.
func ExtractGraphSummary(data []byte) (GraphSummary, error) {
	top, err := wire.DecodeRaw(data)
	if err != nil {
		return GraphSummary{}, fmt.Errorf("graph: top-level: %w", err)
	}
	if len(top) != 1 || top[0].Number != 2 || top[0].Wire != 2 {
		return GraphSummary{}, fmt.Errorf("graph: expected single top-level f2 len-delim envelope")
	}
	inner, err := wire.DecodeRaw(top[0].Bytes)
	if err != nil {
		return GraphSummary{}, fmt.Errorf("graph: envelope: %w", err)
	}

	var g GraphSummary
	for _, f := range inner {
		switch {
		case f.Number == 1 && f.Wire == 2:
			g.GraphID = string(f.Bytes)
		case f.Number == 5 && f.Wire == 2:
			g.Name = string(f.Bytes)
		case f.Number == 6 && f.Wire == 0:
			g.F6 = f.Varint
		case f.Number == 4 && f.Wire == 2:
			n, err := extractNodeSummary(f.Bytes)
			if err != nil {
				return GraphSummary{}, fmt.Errorf("graph: node: %w", err)
			}
			g.Nodes = append(g.Nodes, n)
		case f.Number == 3 && f.Wire == 2:
			// observed decl/message; extract as node-like summary too
			n, err := extractNodeSummary(f.Bytes)
			if err != nil {
				return GraphSummary{}, fmt.Errorf("graph: f3: %w", err)
			}
			// keep as a node entry with no special casing for now; caller can see count
			g.Nodes = append([]NodeSummary{n}, g.Nodes...)
		default:
			// unknown/unconfirmed field: ignore for now (do not fail; do not guess)
		}
	}
	return g, nil
}

func extractNodeSummary(data []byte) (NodeSummary, error) {
	fields, err := wire.DecodeRaw(data)
	if err != nil {
		return NodeSummary{}, err
	}
	var n NodeSummary
	for _, f := range fields {
		switch {
		case f.Number == 1 && f.Wire == 2:
			n.Span = string(f.Bytes)
		case f.Number == 2 && f.Wire == 2:
			n.Name = string(f.Bytes)
		case f.Number == 3 && f.Wire == 0:
			n.F3 = f.Varint
		}
	}
	return n, nil
}

// CompareGraphSummary compares two graph summaries on confirmed/observed fields.
func CompareGraphSummary(a, b GraphSummary) (equal bool, reasons []string) {
	if a.Name != b.Name {
		reasons = append(reasons, fmt.Sprintf("name: %q != %q", a.Name, b.Name))
	}
	if a.F6 != b.F6 {
		reasons = append(reasons, fmt.Sprintf("f6: %d != %d", a.F6, b.F6))
	}
	if len(a.Nodes) != len(b.Nodes) {
		reasons = append(reasons, fmt.Sprintf("node count: %d != %d", len(a.Nodes), len(b.Nodes)))
	}
	n := len(a.Nodes)
	if len(b.Nodes) < n {
		n = len(b.Nodes)
	}
	for i := 0; i < n; i++ {
		if a.Nodes[i].Name != b.Nodes[i].Name {
			reasons = append(reasons, fmt.Sprintf("node[%d].name: %q != %q", i, a.Nodes[i].Name, b.Nodes[i].Name))
		}
		if a.Nodes[i].F3 != b.Nodes[i].F3 {
			reasons = append(reasons, fmt.Sprintf("node[%d].f3: %d != %d", i, a.Nodes[i].F3, b.Nodes[i].F3))
		}
	}
	// GraphID intentionally not compared: may be non-stable across environments.
	return len(reasons) == 0, reasons
}
