// Package compwire is the protobuf wire codec for compiler2.
//
// Design (deliberately different from v1's map-based Msg):
//   - A Message is an ordered list of typed Fields, not a
//     map[int]any. Emit builds messages with a field builder and
//     encodes directly; there is no intermediate any-boxing tree on
//     the hot path.
//   - The schema table is data selected by the Generation's
//     WireSchema ID and held by a Codec value. There is no global
//     "active schema": one process can hold several generations.
//   - Decode preserves unknown fields verbatim (raw wire), so
//     re-encoding a stock message is byte-stable for untouched
//     fields — the validator and comparator depend on that.
//   - Encode validates against the schema first and fails closed:
//     an undeclared field or wrong value kind is an error, never a
//     silently dropped field.
package compwire

// Kind classifies a wire field's value representation.
type Kind int

const (
	KVar Kind = iota
	KStr
	KMsg
	KPacked
	KFixed
	KOpaque
)

func (k Kind) String() string {
	switch k {
	case KVar:
		return "varint"
	case KStr:
		return "string"
	case KMsg:
		return "message"
	case KPacked:
		return "packed"
	case KFixed:
		return "fixed"
	case KOpaque:
		return "opaque"
	}
	return "unknown"
}

// FSpec is one field's schema entry: its name (diagnostics), value
// kind, and sub-message schema for KMsg.
type FSpec struct {
	Name string
	Kind Kind
	Sub  string
}

// Table is one wire schema: message name -> field number -> spec.
type Table map[string]map[int]FSpec

// OB56WireSchemaID is the reviewed OB56 (stock 1.14.0) wire layout.
const OB56WireSchemaID = "ob56-wire-1"

// OB56Table returns the stock field layout. This table is protocol
// data (the stock compiler's protobuf numbering), not compiler
// logic: it is the single most sensitive constant set in the
// codebase, guarded by replay tests against the pinned binary's
// embedded descriptors.
func OB56Table() Table {
	return Table{
		"Graph": {
			1: {"ID", KStr, ""}, 2: {"Rules", KMsg, "Rule"}, 3: {"Variables", KMsg, "VarDef"},
			4: {"Functions", KMsg, "FuncCaller"}, 5: {"Name", KStr, ""}, 6: {"declare", KVar, ""},
		},
		"Rule": {
			1: {"EventType", KVar, ""}, 2: {"CallerData", KMsg, "FuncCaller"},
		},
		"VarDef": {
			1: {"ID", KStr, ""}, 2: {"Name", KStr, ""}, 3: {"TypeID", KVar, ""}, 4: {"Value", KMsg, "VarValue"},
		},
		"FuncCaller": {
			1: {"ID", KStr, ""}, 2: {"Name", KStr, ""}, 3: {"Type", KVar, ""}, 4: {"Params", KMsg, "VarValue"},
			5: {"SubCallerData", KMsg, "FuncCaller"}, 6: {"UseUpvalue", KVar, ""}, 7: {"ParamTypes", KPacked, ""},
			8: {"DefParamInfos", KMsg, "FuncDefParam"}, 9: {"ReturnType", KVar, ""},
		},
		"FuncDefParam": {
			1: {"IsUpvalue", KVar, ""}, 2: {"Type", KVar, ""}, 3: {"OutType", KVar, ""},
		},
		"VarValue": {
			1: {"IsList", KVar, ""}, 2: {"ListValue", KMsg, "VarValue"}, 3: {"FuncValue", KMsg, "FuncCaller"},
			4: {"BoolValue", KVar, ""}, 5: {"IntValue", KVar, ""}, 6: {"FloatValue", KFixed, ""},
			7: {"StringValue", KStr, ""}, 8: {"Vector3Value", KOpaque, ""}, 9: {"EntityRefValue", KStr, ""},
			10: {"QuaternionValue", KOpaque, ""}, 11: {"Vector2Value", KOpaque, ""}, 12: {"LocStringValue", KStr, ""},
			13: {"IsMap", KVar, ""}, 14: {"MapValue", KMsg, "MapValue"}, 15: {"IsFuncPoint", KVar, ""},
			16: {"IsInt64", KVar, ""}, 17: {"Int64Value", KVar, ""}, 18: {"BigFloatValue", KMsg, "BigFloatValue"},
		},
		"BigFloatValue": {
			1: {"Mantissa", KVar, ""}, 2: {"Exponent", KVar, ""},
		},
		"MapValue": {
			1: {"Keys", KMsg, "VarValue"}, 2: {"Values", KMsg, "VarValue"},
		},
		"Assembly": {
			1: {"CustomTypeMap", KMsg, "TypeTree"}, 2: {"CustomEnumData", KMsg, "EnumType"},
			3: {"CustomEventData", KMsg, "CustomEvent"}, 4: {"CustomAPIData", KMsg, "CustomAPI"},
			5: {"OriginalScriptPath", KStr, ""},
		},
		"TypeTree": {
			1: {"TypeMap", KMsg, "UgcType"}, 2: {"CmpProps", KMsg, "TypeProp"}, 3: {"Components", KMsg, "TypeComp"},
		},
		"UgcType": {
			1: {"Declare", KVar, ""}, 2: {"BaseTypeIDs", KPacked, ""}, 3: {"AcceptTypeIDs", KPacked, ""},
			4: {"ID", KVar, ""}, 5: {"Name", KStr, ""}, 6: {"GenericsID", KVar, ""},
			7: {"T0ID", KVar, ""}, 8: {"Attributes", KVar, ""}, 9: {"T1ID", KVar, ""},
		},
		"TypeProp": {
			1: {"ID", KVar, ""}, 2: {"Type", KVar, ""}, 3: {"DefaultValue", KMsg, "VarValue"},
			4: {"Attributes", KVar, ""}, 5: {"Name", KStr, ""},
		},
		"TypeComp": {
			1: {"ID", KVar, ""}, 2: {"Props", KPacked, ""}, 3: {"Addables", KPacked, ""}, 4: {"MutuallyExclusives", KPacked, ""},
		},
		"EnumType": {
			1: {"TypeID", KVar, ""}, 2: {"ItemTypeID", KVar, ""}, 3: {"ItemData", KMsg, "EnumItem"}, 4: {"Name", KStr, ""},
		},
		"EnumItem": {
			1: {"Name", KStr, ""}, 2: {"Value", KMsg, "VarValue"},
		},
		"CustomEvent": {
			1: {"ID", KVar, ""}, 2: {"Name", KStr, ""}, 3: {"ArgsType", KPacked, ""}, 5: {"ArgsName", KStr, ""}, 4: {"Attribute", KVar, ""},
		},
		"CustomAPI": {
			1: {"Attribute", KVar, ""}, 2: {"ID", KVar, ""}, 3: {"Name", KStr, ""},
			4: {"Args", KMsg, "CustomParam"}, 5: {"ReturnType", KVar, ""},
		},
		"CustomParam": {
			1: {"IsOut", KVar, ""}, 2: {"Type", KVar, ""}, 3: {"Name", KStr, ""},
		},
	}
}

// Field numbers used across emit/validate/parity. These are indexes
// into the schema table above, not independent constants: a test
// (TestFieldNumbersMatchSchema) pins every entry against OB56Table.
const (
	GraphFieldID        = 1
	GraphFieldRules     = 2
	GraphFieldVariables = 3
	GraphFieldFunctions = 4
	GraphFieldName      = 5
	GraphFieldDeclare   = 6

	RuleFieldEventType  = 1
	RuleFieldCallerData = 2

	VarDefFieldID     = 1
	VarDefFieldName   = 2
	VarDefFieldTypeID = 3
	VarDefFieldValue  = 4

	FuncCallerFieldID            = 1
	FuncCallerFieldName          = 2
	FuncCallerFieldType          = 3
	FuncCallerFieldParams        = 4
	FuncCallerFieldSubCallerData = 5
	FuncCallerFieldUseUpvalue    = 6
	FuncCallerFieldParamTypes    = 7
	FuncCallerFieldDefParamInfos = 8
	FuncCallerFieldReturnType    = 9

	FuncDefParamFieldIsUpvalue = 1
	FuncDefParamFieldType      = 2
	FuncDefParamFieldOutType   = 3

	VarValueFieldIsList         = 1
	VarValueFieldListValue      = 2
	VarValueFieldFuncValue      = 3
	VarValueFieldBoolValue      = 4
	VarValueFieldIntValue       = 5
	VarValueFieldFloatValue     = 6
	VarValueFieldStringValue    = 7
	VarValueFieldVector3Value   = 8
	VarValueFieldEntityRefValue = 9
	VarValueFieldQuaternion     = 10
	VarValueFieldVector2Value   = 11
	VarValueFieldLocString      = 12
	VarValueFieldIsMap          = 13
	VarValueFieldMapValue       = 14
	VarValueFieldIsFuncPoint    = 15
	VarValueFieldIsInt64        = 16
	VarValueFieldInt64Value     = 17
	VarValueFieldBigFloatValue  = 18

	BigFloatFieldMantissa = 1
	BigFloatFieldExponent = 2

	MapValueFieldKeys   = 1
	MapValueFieldValues = 2

	AssemblyFieldCustomTypeMap  = 1
	AssemblyFieldCustomEnumData = 2
	AssemblyFieldCustomEvent    = 3
	AssemblyFieldCustomAPI      = 4
	AssemblyFieldScriptPath     = 5

	TypeTreeFieldTypeMap    = 1
	TypeTreeFieldCmpProps   = 2
	TypeTreeFieldComponents = 3

	UgcTypeFieldDeclare     = 1
	UgcTypeFieldBaseTypeIDs = 2
	UgcTypeFieldAcceptIDs   = 3
	UgcTypeFieldID          = 4
	UgcTypeFieldName        = 5
	UgcTypeFieldGenericsID  = 6
	UgcTypeFieldT0ID        = 7
	UgcTypeFieldAttributes  = 8
	UgcTypeFieldT1ID        = 9

	TypePropFieldID           = 1
	TypePropFieldType         = 2
	TypePropFieldDefaultValue = 3
	TypePropFieldAttributes   = 4
	TypePropFieldName         = 5

	TypeCompFieldID                = 1
	TypeCompFieldProps             = 2
	TypeCompFieldAddables          = 3
	TypeCompFieldMutuallyExclusive = 4

	EnumTypeFieldTypeID     = 1
	EnumTypeFieldItemTypeID = 2
	EnumTypeFieldItemData   = 3
	EnumTypeFieldName       = 4

	EnumItemFieldName  = 1
	EnumItemFieldValue = 2

	CustomEventFieldID        = 1
	CustomEventFieldName      = 2
	CustomEventFieldArgsType  = 3
	CustomEventFieldArgsName  = 5
	CustomEventFieldAttribute = 4

	CustomAPIFieldAttribute  = 1
	CustomAPIFieldID         = 2
	CustomAPIFieldName       = 3
	CustomAPIFieldArgs       = 4
	CustomAPIFieldReturnType = 5

	CustomParamFieldIsOut = 1
	CustomParamFieldType  = 2
	CustomParamFieldName  = 3
)
