package ob56

import (
	"fmt"

	"craftland/compiler-v2/internal/wire"
)

// RealGraph is a minimal, fact-backed representation of a stock compiled graph
// envelope (F-M4B-002 / F-M4B-003). Only confirmed fields are represented.
// Unknown inner node fields are intentionally not modeled (fail-closed:
// we do not fabricate them).
type RealGraph struct {
	GraphID string
	Name    string
	F6      uint64
	Nodes   []RealNode
}

type RealNode struct {
	Span string
	Name string
	F3   uint64
}

// EncodeRealGraphEnvelope encodes the confirmed envelope structure as protobuf
// wire. This is a partial/fact-backed encoder: it emits only confirmed fields.
func EncodeRealGraphEnvelope(g RealGraph) ([]byte, error) {
	var inner []wire.RawField
	if g.GraphID != "" {
		inner = append(inner, wire.RawField{Number: 1, Wire: 2, Bytes: []byte(g.GraphID)})
	}
	for _, n := range g.Nodes {
		nb, err := EncodeRealNodeHeader(n)
		if err != nil {
			return nil, err
		}
		inner = append(inner, wire.RawField{Number: 4, Wire: 2, Bytes: nb})
	}
	if g.Name != "" {
		inner = append(inner, wire.RawField{Number: 5, Wire: 2, Bytes: []byte(g.Name)})
	}
	if g.F6 != 0 {
		inner = append(inner, wire.RawField{Number: 6, Wire: 0, Varint: g.F6})
	}
	innerBytes, err := wire.EncodeRaw(inner)
	if err != nil {
		return nil, err
	}
	top := []wire.RawField{{Number: 2, Wire: 2, Bytes: innerBytes}}
	return wire.EncodeRaw(top)
}

func EncodeRealNodeHeader(n RealNode) ([]byte, error) {
	var fields []wire.RawField
	if n.Span != "" {
		fields = append(fields, wire.RawField{Number: 1, Wire: 2, Bytes: []byte(n.Span)})
	}
	if n.Name != "" {
		fields = append(fields, wire.RawField{Number: 2, Wire: 2, Bytes: []byte(n.Name)})
	}
	// f3 is always emitted when present in observed nodes; emit even if 0? keep explicit.
	fields = append(fields, wire.RawField{Number: 3, Wire: 0, Varint: n.F3})
	return wire.EncodeRaw(fields)
}

// DecodeRealGraphEnvelope decodes the confirmed envelope/header fields from a
// stock-compiled graph protobuf. Unknown fields are ignored (not guessed).
func DecodeRealGraphEnvelope(data []byte) (RealGraph, error) {
	top, err := wire.DecodeRaw(data)
	if err != nil {
		return RealGraph{}, fmt.Errorf("graph: top-level: %w", err)
	}
	if len(top) != 1 || top[0].Number != 2 || top[0].Wire != 2 {
		return RealGraph{}, fmt.Errorf("graph: expected single top-level f2 envelope")
	}
	inner, err := wire.DecodeRaw(top[0].Bytes)
	if err != nil {
		return RealGraph{}, fmt.Errorf("graph: envelope: %w", err)
	}
	var g RealGraph
	for _, f := range inner {
		switch {
		case f.Number == 1 && f.Wire == 2:
			g.GraphID = string(f.Bytes)
		case f.Number == 5 && f.Wire == 2:
			g.Name = string(f.Bytes)
		case f.Number == 6 && f.Wire == 0:
			g.F6 = f.Varint
		case f.Number == 4 && f.Wire == 2:
			n, err := DecodeRealNodeHeader(f.Bytes)
			if err != nil {
				return RealGraph{}, err
			}
			g.Nodes = append(g.Nodes, n)
		case f.Number == 3 && f.Wire == 2:
			n, err := DecodeRealNodeHeader(f.Bytes)
			if err != nil {
				return RealGraph{}, err
			}
			g.Nodes = append([]RealNode{n}, g.Nodes...)
		default:
			// unknown field: ignore
		}
	}
	return g, nil
}

func DecodeRealNodeHeader(data []byte) (RealNode, error) {
	fields, err := wire.DecodeRaw(data)
	if err != nil {
		return RealNode{}, err
	}
	var n RealNode
	for _, f := range fields {
		switch {
		case f.Number == 1 && f.Wire == 2:
			n.Span = string(f.Bytes)
		case f.Number == 2 && f.Wire == 2:
			n.Name = string(f.Bytes)
		case f.Number == 3 && f.Wire == 0:
			n.F3 = f.Varint
		default:
			// unknown/inner field: ignore (fail-closed on semantics)
		}
	}
	return n, nil
}

// RealFCCBEnvelope is a partial, fact-backed view of a stock .fccb output.
// Confirmed (F-M4B-004): top-level f2 envelope contains f5 display path.
// Inner f1 content exists but full schema is not confirmed (fail-closed).
type RealFCCBEnvelope struct {
	Path    string
	RawF1   []byte // opaque inner payload; preserved but not semantically decoded
}

// DecodeRealFCCBEnvelope decodes confirmed fields from a stock .fccb file.
func DecodeRealFCCBEnvelope(data []byte) (RealFCCBEnvelope, error) {
	top, err := wire.DecodeRaw(data)
	if err != nil {
		return RealFCCBEnvelope{}, fmt.Errorf("fccb: top-level: %w", err)
	}
	if len(top) != 1 || top[0].Number != 2 || top[0].Wire != 2 {
		return RealFCCBEnvelope{}, fmt.Errorf("fccb: expected single top-level f2 envelope")
	}
	inner, err := wire.DecodeRaw(top[0].Bytes)
	if err != nil {
		return RealFCCBEnvelope{}, fmt.Errorf("fccb: envelope: %w", err)
	}
	var out RealFCCBEnvelope
	for _, f := range inner {
		switch {
		case f.Number == 5 && f.Wire == 2:
			out.Path = string(f.Bytes)
		case f.Number == 1 && f.Wire == 2:
			out.RawF1 = append([]byte{}, f.Bytes...)
		default:
			// unknown: ignore
		}
	}
	return out, nil
}

// EncodeRealFCCBEnvelope encodes the confirmed envelope fields.
// It preserves RawF1 opaquely when provided (no semantic fabrication).
func EncodeRealFCCBEnvelope(e RealFCCBEnvelope) ([]byte, error) {
	var inner []wire.RawField
	if len(e.RawF1) > 0 {
		inner = append(inner, wire.RawField{Number: 1, Wire: 2, Bytes: e.RawF1})
	}
	if e.Path != "" {
		inner = append(inner, wire.RawField{Number: 5, Wire: 2, Bytes: []byte(e.Path)})
	}
	innerBytes, err := wire.EncodeRaw(inner)
	if err != nil {
		return nil, err
	}
	return wire.EncodeRaw([]wire.RawField{{Number: 2, Wire: 2, Bytes: innerBytes}})
}

// RealEmitter emits fact-backed real stock container structures.
// It is partial by design: only confirmed fields are emitted.
// It does NOT claim full stock parity for .fcg/.fccb.
type RealEmitter struct{}

func (RealEmitter) EmitGraphEnvelope(g RealGraph) ([]byte, error) {
	return EncodeRealGraphEnvelope(g)
}

func (RealEmitter) EmitFCCBEnvelope(e RealFCCBEnvelope) ([]byte, error) {
	return EncodeRealFCCBEnvelope(e)
}
