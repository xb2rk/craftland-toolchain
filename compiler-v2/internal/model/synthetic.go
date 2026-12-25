package model

// SyntheticOB56Registry is a small, explicit schema registry used by M2 tests.
//
// Why synthetic: real OB56 field numbers/encodings are stock facts (deferred to
// M4 conformance/REA). M2 still needs a model-driven, deterministic emit path,
// so we pin a synthetic schema here as data. Swapping to real facts means
// replacing/augmenting descriptors, not rewriting the encoder.
type SyntheticOB56Registry struct{}

func (SyntheticOB56Registry) Version() SchemaVersion { return "synthetic-ob56-m2" }

func (SyntheticOB56Registry) Message(name string) (MessageDesc, bool) {
	d, ok := syntheticMessages[name]
	return d, ok
}

// Schema/message names. Kept as constants to avoid string drift at call sites.
const (
	SchemaProgram = "Program"
	SchemaGraph   = "Graph"
	SchemaField   = "Field"
	SchemaFunc    = "Func"
	SchemaParam   = "Param"
	SchemaInstr   = "Instr"
	SchemaValue   = "Value"
)

var syntheticMessages = map[string]MessageDesc{
	SchemaProgram: {
		Name: SchemaProgram,
		Fields: []FieldDesc{
			{Name: "graphs", Number: 1, Kind: FieldKindMessage, Cardinality: CardinalityRepeated, MessageSchema: SchemaGraph},
		},
	},
	SchemaGraph: {
		Name: SchemaGraph,
		Fields: []FieldDesc{
			{Name: "id", Number: 1, Kind: FieldKindU32, Cardinality: CardinalitySingle},
			{Name: "name", Number: 2, Kind: FieldKindString, Cardinality: CardinalitySingle},
			{Name: "fields", Number: 3, Kind: FieldKindMessage, Cardinality: CardinalityRepeated, MessageSchema: SchemaField},
			{Name: "funcs", Number: 4, Kind: FieldKindMessage, Cardinality: CardinalityRepeated, MessageSchema: SchemaFunc},
		},
	},
	SchemaField: {
		Name: SchemaField,
		Fields: []FieldDesc{
			{Name: "slot", Number: 1, Kind: FieldKindU32, Cardinality: CardinalitySingle},
			{Name: "name", Number: 2, Kind: FieldKindString, Cardinality: CardinalitySingle},
			{Name: "type_id", Number: 3, Kind: FieldKindU32, Cardinality: CardinalitySingle},
			{Name: "init", Number: 4, Kind: FieldKindMessage, Cardinality: CardinalitySingle, MessageSchema: SchemaValue},
		},
	},
	SchemaFunc: {
		Name: SchemaFunc,
		Fields: []FieldDesc{
			{Name: "slot", Number: 1, Kind: FieldKindU32, Cardinality: CardinalitySingle},
			{Name: "name", Number: 2, Kind: FieldKindString, Cardinality: CardinalitySingle},
			{Name: "return_type", Number: 3, Kind: FieldKindU32, Cardinality: CardinalitySingle},
			{Name: "params", Number: 4, Kind: FieldKindMessage, Cardinality: CardinalityRepeated, MessageSchema: SchemaParam},
			{Name: "body", Number: 5, Kind: FieldKindMessage, Cardinality: CardinalityRepeated, MessageSchema: SchemaInstr},
		},
	},
	SchemaParam: {
		Name: SchemaParam,
		Fields: []FieldDesc{
			{Name: "slot", Number: 1, Kind: FieldKindU32, Cardinality: CardinalitySingle},
			{Name: "name", Number: 2, Kind: FieldKindString, Cardinality: CardinalitySingle},
			{Name: "type_id", Number: 3, Kind: FieldKindU32, Cardinality: CardinalitySingle},
		},
	},
	SchemaInstr: {
		Name: SchemaInstr,
		Fields: []FieldDesc{
			{Name: "kind", Number: 1, Kind: FieldKindU32, Cardinality: CardinalitySingle},
			{Name: "target_slot", Number: 2, Kind: FieldKindU32, Cardinality: CardinalitySingle},
			{Name: "value", Number: 3, Kind: FieldKindMessage, Cardinality: CardinalitySingle, MessageSchema: SchemaValue},
		},
	},
	SchemaValue: {
		Name: SchemaValue,
		Fields: []FieldDesc{
			{Name: "kind", Number: 1, Kind: FieldKindU32, Cardinality: CardinalitySingle},
			{Name: "int", Number: 2, Kind: FieldKindS32, Cardinality: CardinalitySingle},
			{Name: "bool", Number: 3, Kind: FieldKindBool, Cardinality: CardinalitySingle},
			{Name: "string", Number: 4, Kind: FieldKindString, Cardinality: CardinalitySingle},
			{Name: "ref_slot", Number: 5, Kind: FieldKindU32, Cardinality: CardinalitySingle},
			{Name: "ref_name", Number: 6, Kind: FieldKindString, Cardinality: CardinalitySingle},
		},
	},
}
