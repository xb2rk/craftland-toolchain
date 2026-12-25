package compwire

// StockOB56Schema is the stock OB56 protobuf schema (data, not logic).
//
// Provenance: field numbers/kinds ported from v1 compiler/internal/compwire
// Schemas table (oracle-verified in v1 stock-parity workflow). Represented as
// typed descriptors for v2 maintainability.
// DEBT-M4B-001: borrowed/oracle-verified; confirm by REA+Ghidra fact when a
// mismatch is observed by conformance harness.

func StockOB56Schema() Schema {
	return stockOB56Schema
}

var stockOB56Schema = &staticSchema{messages: map[string]MessageSpec{

	"Graph": {Name: "Graph", Fields: []FieldSpec{
		{Number: 1, Name: "ID", Kind: KindString, Message: ""},
		{Number: 2, Name: "Rules", Kind: KindMessage, Message: "Rule"},
		{Number: 3, Name: "Variables", Kind: KindMessage, Message: "VarDef"},
		{Number: 4, Name: "Functions", Kind: KindMessage, Message: "FuncCaller"},
		{Number: 5, Name: "Name", Kind: KindString, Message: ""},
		{Number: 6, Name: "declare", Kind: KindVarint, Message: ""},
	}},
	"Rule": {Name: "Rule", Fields: []FieldSpec{
		{Number: 1, Name: "EventType", Kind: KindVarint, Message: ""},
		{Number: 2, Name: "CallerData", Kind: KindMessage, Message: "FuncCaller"},
	}},
	"VarDef": {Name: "VarDef", Fields: []FieldSpec{
		{Number: 1, Name: "ID", Kind: KindString, Message: ""},
		{Number: 2, Name: "Name", Kind: KindString, Message: ""},
		{Number: 3, Name: "TypeID", Kind: KindVarint, Message: ""},
		{Number: 4, Name: "Value", Kind: KindMessage, Message: "VarValue"},
	}},
	"FuncCaller": {Name: "FuncCaller", Fields: []FieldSpec{
		{Number: 1, Name: "ID", Kind: KindString, Message: ""},
		{Number: 2, Name: "Name", Kind: KindString, Message: ""},
		{Number: 3, Name: "Type", Kind: KindVarint, Message: ""},
		{Number: 4, Name: "Params", Kind: KindMessage, Message: "VarValue"},
		{Number: 5, Name: "SubCallerData", Kind: KindMessage, Message: "FuncCaller"},
		{Number: 6, Name: "UseUpvalue", Kind: KindVarint, Message: ""},
		{Number: 7, Name: "ParamTypes", Kind: KindPackedVarint, Message: ""},
		{Number: 8, Name: "DefParamInfos", Kind: KindMessage, Message: "FuncDefParam"},
		{Number: 9, Name: "ReturnType", Kind: KindVarint, Message: ""},
	}},
	"FuncDefParam": {Name: "FuncDefParam", Fields: []FieldSpec{
		{Number: 1, Name: "IsUpvalue", Kind: KindVarint, Message: ""},
		{Number: 2, Name: "Type", Kind: KindVarint, Message: ""},
		{Number: 3, Name: "OutType", Kind: KindVarint, Message: ""},
	}},
	"VarValue": {Name: "VarValue", Fields: []FieldSpec{
		{Number: 1, Name: "IsList", Kind: KindVarint, Message: ""},
		{Number: 2, Name: "ListValue", Kind: KindMessage, Message: "VarValue"},
		{Number: 3, Name: "FuncValue", Kind: KindMessage, Message: "FuncCaller"},
		{Number: 4, Name: "BoolValue", Kind: KindVarint, Message: ""},
		{Number: 5, Name: "IntValue", Kind: KindVarint, Message: ""},
		{Number: 6, Name: "FloatValue", Kind: KindFixed32, Message: ""},
		{Number: 7, Name: "StringValue", Kind: KindString, Message: ""},
		{Number: 8, Name: "Vector3Value", Kind: KindBytes, Message: ""},
		{Number: 9, Name: "EntityRefValue", Kind: KindString, Message: ""},
		{Number: 10, Name: "QuaternionValue", Kind: KindBytes, Message: ""},
		{Number: 11, Name: "Vector2Value", Kind: KindBytes, Message: ""},
		{Number: 12, Name: "LocStringValue", Kind: KindString, Message: ""},
		{Number: 13, Name: "IsMap", Kind: KindVarint, Message: ""},
		{Number: 14, Name: "MapValue", Kind: KindMessage, Message: "MapValue"},
		{Number: 15, Name: "IsFuncPoint", Kind: KindVarint, Message: ""},
		{Number: 16, Name: "IsInt64", Kind: KindVarint, Message: ""},
		{Number: 17, Name: "Int64Value", Kind: KindVarint, Message: ""},
		{Number: 18, Name: "BigFloatValue", Kind: KindMessage, Message: "BigFloatValue"},
	}},
	"BigFloatValue": {Name: "BigFloatValue", Fields: []FieldSpec{
		{Number: 1, Name: "Mantissa", Kind: KindVarint, Message: ""},
		{Number: 2, Name: "Exponent", Kind: KindVarint, Message: ""},
	}},
	"MapValue": {Name: "MapValue", Fields: []FieldSpec{
		{Number: 1, Name: "Keys", Kind: KindMessage, Message: "VarValue"},
		{Number: 2, Name: "Values", Kind: KindMessage, Message: "VarValue"},
	}},
	"Assembly": {Name: "Assembly", Fields: []FieldSpec{
		{Number: 1, Name: "CustomTypeMap", Kind: KindMessage, Message: "TypeTree"},
		{Number: 2, Name: "CustomEnumData", Kind: KindMessage, Message: "EnumType"},
		{Number: 3, Name: "CustomEventData", Kind: KindMessage, Message: "CustomEvent"},
		{Number: 4, Name: "CustomAPIData", Kind: KindMessage, Message: "CustomAPI"},
		{Number: 5, Name: "OriginalScriptPath", Kind: KindString, Message: ""},
	}},
	"TypeTree": {Name: "TypeTree", Fields: []FieldSpec{
		{Number: 1, Name: "TypeMap", Kind: KindMessage, Message: "UgcType"},
		{Number: 2, Name: "CmpProps", Kind: KindMessage, Message: "TypeProp"},
		{Number: 3, Name: "Components", Kind: KindMessage, Message: "TypeComp"},
	}},
	"UgcType": {Name: "UgcType", Fields: []FieldSpec{
		{Number: 1, Name: "Declare", Kind: KindVarint, Message: ""},
		{Number: 2, Name: "BaseTypeIDs", Kind: KindPackedVarint, Message: ""},
		{Number: 3, Name: "AcceptTypeIDs", Kind: KindPackedVarint, Message: ""},
		{Number: 4, Name: "ID", Kind: KindVarint, Message: ""},
		{Number: 5, Name: "Name", Kind: KindString, Message: ""},
		{Number: 6, Name: "GenericsID", Kind: KindVarint, Message: ""},
		{Number: 7, Name: "T0ID", Kind: KindVarint, Message: ""},
		{Number: 8, Name: "Attributes", Kind: KindVarint, Message: ""},
		{Number: 9, Name: "T1ID", Kind: KindVarint, Message: ""},
	}},
	"TypeProp": {Name: "TypeProp", Fields: []FieldSpec{
		{Number: 1, Name: "ID", Kind: KindVarint, Message: ""},
		{Number: 2, Name: "Type", Kind: KindVarint, Message: ""},
		{Number: 3, Name: "DefaultValue", Kind: KindMessage, Message: "VarValue"},
		{Number: 4, Name: "Attributes", Kind: KindVarint, Message: ""},
		{Number: 5, Name: "Name", Kind: KindString, Message: ""},
	}},
	"TypeComp": {Name: "TypeComp", Fields: []FieldSpec{
		{Number: 1, Name: "ID", Kind: KindVarint, Message: ""},
		{Number: 2, Name: "Props", Kind: KindPackedVarint, Message: ""},
		{Number: 3, Name: "Addables", Kind: KindPackedVarint, Message: ""},
		{Number: 4, Name: "MutuallyExclusives", Kind: KindPackedVarint, Message: ""},
	}},
	"EnumType": {Name: "EnumType", Fields: []FieldSpec{
		{Number: 1, Name: "TypeID", Kind: KindVarint, Message: ""},
		{Number: 2, Name: "ItemTypeID", Kind: KindVarint, Message: ""},
		{Number: 3, Name: "ItemData", Kind: KindMessage, Message: "EnumItem"},
		{Number: 4, Name: "Name", Kind: KindString, Message: ""},
	}},
	"EnumItem": {Name: "EnumItem", Fields: []FieldSpec{
		{Number: 1, Name: "Name", Kind: KindString, Message: ""},
		{Number: 2, Name: "Value", Kind: KindMessage, Message: "VarValue"},
	}},
	"CustomEvent": {Name: "CustomEvent", Fields: []FieldSpec{
		{Number: 1, Name: "ID", Kind: KindVarint, Message: ""},
		{Number: 2, Name: "Name", Kind: KindString, Message: ""},
		{Number: 3, Name: "ArgsType", Kind: KindPackedVarint, Message: ""},
		{Number: 4, Name: "Attribute", Kind: KindVarint, Message: ""},
		{Number: 5, Name: "ArgsName", Kind: KindString, Message: ""},
	}},
	"CustomAPI": {Name: "CustomAPI", Fields: []FieldSpec{
		{Number: 1, Name: "Attribute", Kind: KindVarint, Message: ""},
		{Number: 2, Name: "ID", Kind: KindVarint, Message: ""},
		{Number: 3, Name: "Name", Kind: KindString, Message: ""},
		{Number: 4, Name: "Args", Kind: KindMessage, Message: "CustomParam"},
		{Number: 5, Name: "ReturnType", Kind: KindVarint, Message: ""},
	}},
	"CustomParam": {Name: "CustomParam", Fields: []FieldSpec{
		{Number: 1, Name: "IsOut", Kind: KindVarint, Message: ""},
		{Number: 2, Name: "Type", Kind: KindVarint, Message: ""},
		{Number: 3, Name: "Name", Kind: KindString, Message: ""},
	}},
}}

type staticSchema struct { messages map[string]MessageSpec }

func (s *staticSchema) Message(name string) (MessageSpec, bool) {
	m, ok := s.messages[name]
	return m, ok
}

