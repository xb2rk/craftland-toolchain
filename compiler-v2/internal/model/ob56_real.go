package model

// OB56RealGraphEnvelope is a PARTIAL, fact-backed descriptor of the stock
// compiled graph (.fcg) protobuf envelope observed in F-M4B-002.
//
// It is NOT a complete schema. Only fields confirmed by observed decode of a
// real stock output are listed. Unknown/reserved fields must not be invented.
// As more REA+Ghidra facts land, extend this descriptor (data, not logic).
//
// Observed (Lib.fcg, mini fixture, stock fccompile_external.exe 3349e38d...):
//
//	top-level: field 2 (len-delim) = graph message
//	graph message:
//	  f1 (len, string)  = graph id (base64url-ish name used as manifest key)
//	  f3 (len, message) = node/decl (observed; inner schema pending)
//	  f4 (len, message) = node/decl repeated (observed; inner schema pending)
//	  f5 (len, string)  = graph name (e.g. "Lib")
//	  f6 (varint)       = observed integer (e.g. 21); semantics pending REA fact
const OB56RealGraphEnvelopeSchemaVersion SchemaVersion = "ob56-real-envelope-v0-fm4b002"

type OB56RealGraphEnvelopeRegistry struct{}

func (OB56RealGraphEnvelopeRegistry) Version() SchemaVersion { return OB56RealGraphEnvelopeSchemaVersion }

func (OB56RealGraphEnvelopeRegistry) Message(name string) (MessageDesc, bool) {
	switch name {
	case "StockGraphFile":
		return MessageDesc{
			Name: name,
			Fields: []FieldDesc{
				{Number: 2, Name: "graph", Kind: FieldKindMessage, MessageSchema: "StockGraph", Cardinality: CardinalitySingle},
			},
		}, true
	case "StockGraph":
		return MessageDesc{
			Name: name,
			Fields: []FieldDesc{
				{Number: 1, Name: "graph_id", Kind: FieldKindString, Cardinality: CardinalitySingle},
				{Number: 3, Name: "decl_a", Kind: FieldKindMessage, MessageSchema: "RawNode", Cardinality: CardinalitySingle},
				{Number: 4, Name: "node", Kind: FieldKindMessage, MessageSchema: "RawNode", Cardinality: CardinalityRepeated},
				{Number: 5, Name: "name", Kind: FieldKindString, Cardinality: CardinalitySingle},
				{Number: 6, Name: "f6", Kind: FieldKindU32, Cardinality: CardinalitySingle},
			},
		}, true
	case "RawNode":
		// Opaque placeholder: real node schema not yet fully confirmed.
		// Kept as a named schema so the descriptor is explicit about the gap.
		return MessageDesc{Name: name, Fields: []FieldDesc{}}, true
	case "GraphNodeHeaderObserved":
		// Partial observed header (F-M4B-003). Inner nested fields intentionally omitted.
		return MessageDesc{
			Name: name,
			Fields: []FieldDesc{
				{Number: 1, Name: "span", Kind: FieldKindString, Cardinality: CardinalitySingle},
				{Number: 2, Name: "name", Kind: FieldKindString, Cardinality: CardinalitySingle},
				{Number: 3, Name: "f3", Kind: FieldKindU32, Cardinality: CardinalitySingle},
			},
		}, true
	default:
		return MessageDesc{}, false
	}
}
