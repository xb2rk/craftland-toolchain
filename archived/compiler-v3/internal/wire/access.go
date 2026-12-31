package wire

// MsgStr returns the first string value of field f, or empty when absent.
func MsgStr(m *Msg, f int) string {
	if m == nil {
		return ""
	}
	if vs := m.V[f]; len(vs) > 0 {
		if s, ok := vs[0].(string); ok {
			return s
		}
	}
	return ""
}

// MsgVar returns the first varint value of field f.
func MsgVar(m *Msg, f int) (uint64, bool) {
	if m == nil {
		return 0, false
	}
	if vs := m.V[f]; len(vs) > 0 {
		if u, ok := vs[0].(uint64); ok {
			return u, true
		}
	}
	return 0, false
}

// MsgList returns all message values of field f in order.
func MsgList(m *Msg, f int) []*Msg {
	if m == nil {
		return nil
	}
	var out []*Msg
	for _, v := range m.V[f] {
		if sub, ok := v.(*Msg); ok {
			out = append(out, sub)
		}
	}
	return out
}

// MsgFirst returns the first message value of field f, or nil.
func MsgFirst(m *Msg, f int) *Msg {
	l := MsgList(m, f)
	if len(l) > 0 {
		return l[0]
	}
	return nil
}

// MsgPacked returns the packed varint list stored as field f, or nil.
func MsgPacked(m *Msg, f int) []uint64 {
	if m == nil {
		return nil
	}
	if vs := m.V[f]; len(vs) > 0 {
		if p, ok := vs[0].([]uint64); ok {
			return p
		}
	}
	return nil
}

// Field numbers for the Assembly / TypeTree / UgcType / EnumType /
// EnumItem / VarValue schemas as parsed from .fccb assemblies.
// Schemas above is the source of truth; these constants are aliases
// locked to it by TestFieldConstantsMatchSchemas (access_sync_test.go).
const (
	AssemblyFieldCustomTypeMap  = 1
	AssemblyFieldCustomEnumData = 2
	TypeTreeFieldTypeMap        = 1
	UgcTypeFieldDeclare         = 1
	UgcTypeFieldID              = 4
	UgcTypeFieldName            = 5
	UgcTypeDeclareTuple         = 64
	EnumTypeFieldTypeID         = 1
	EnumTypeFieldItemTypeID     = 2
	EnumTypeFieldItemData       = 3
	EnumTypeFieldName           = 4
	EnumItemFieldName           = 1
	EnumItemFieldValue          = 2
	VarValueFieldIntValue       = 5
)

// Field numbers for the Graph / Rule / VarDef / FuncCaller /
// FuncDefParam / VarValue / MapValue schemas, plus the remaining
// Assembly / TypeTree / UgcType / TypeProp / TypeComp / CustomEvent /
// CustomAPI / CustomParam fields. Locked to Schemas above by
// TestFieldConstantsMatchSchemas.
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
	VarValueFieldStringValue    = 7
	VarValueFieldEntityRefValue = 9
	VarValueFieldLocStringValue = 12
	VarValueFieldIsMap          = 13
	VarValueFieldIsFuncPoint    = 15
	VarValueFieldMapValue       = 14
	VarValueFieldIsInt64        = 16
	VarValueFieldInt64Value     = 17
	VarValueFieldBigFloatValue  = 18

	BigFloatValueFieldMantissa = 1
	BigFloatValueFieldExponent = 2

	MapValueFieldKeys   = 1
	MapValueFieldValues = 2

	AssemblyFieldCustomEventData = 3
	AssemblyFieldCustomAPIData   = 4

	TypeTreeFieldCmpProps   = 2
	TypeTreeFieldComponents = 3

	UgcTypeFieldBaseTypeIDs   = 2
	UgcTypeFieldAcceptTypeIDs = 3
	UgcTypeFieldGenericsID    = 6
	UgcTypeFieldT0ID          = 7
	UgcTypeFieldT1ID          = 9

	TypePropFieldID   = 1
	TypePropFieldType = 2
	TypePropFieldName = 5

	TypeCompFieldID                 = 1
	TypeCompFieldProps              = 2
	TypeCompFieldAddables           = 3
	TypeCompFieldMutuallyExclusives = 4

	CustomEventFieldID       = 1
	CustomEventFieldName     = 2
	CustomEventFieldArgsType = 3

	CustomAPIFieldAttribute  = 1
	CustomAPIFieldID         = 2
	CustomAPIFieldReturnType = 5

	CustomParamFieldType = 2
)

// IDFieldSpaces classifies numeric schema fields by ID space for the
// canonical comparator. It lives beside Schemas so the comparator
// table is generated from schema data, not hand-copied numbers.
// Values: "type", "owner.property", "event", "api".
var IDFieldSpaces = map[string]map[int]string{
	"UgcType":     {UgcTypeFieldBaseTypeIDs: "type", UgcTypeFieldAcceptTypeIDs: "type", UgcTypeFieldID: "type", UgcTypeFieldGenericsID: "type", UgcTypeFieldT0ID: "type", UgcTypeFieldT1ID: "type"},
	"TypeProp":    {TypePropFieldID: "owner.property", TypePropFieldType: "type"},
	"TypeComp":    {TypeCompFieldID: "type", TypeCompFieldProps: "owner.property", TypeCompFieldAddables: "type", TypeCompFieldMutuallyExclusives: "type"},
	"EnumType":    {EnumTypeFieldTypeID: "type", EnumTypeFieldItemTypeID: "type"},
	"CustomEvent": {CustomEventFieldID: "event", CustomEventFieldArgsType: "type"},
	"CustomAPI":   {CustomAPIFieldID: "api", CustomAPIFieldReturnType: "type"},
	"CustomParam": {CustomParamFieldType: "type"},
	"VarDef":      {VarDefFieldTypeID: "type"},
	// Boxed int64 values above the OB56 floor are allocated IDs
	// (typeof/property operands); parity renames only those
	// (magnitude gate), small literals compare literally.
	"VarValue":     {VarValueFieldInt64Value: "type"},
	"Rule":         {RuleFieldEventType: "event"},
	"FuncCaller":   {FuncCallerFieldType: "api", FuncCallerFieldParamTypes: "type", FuncCallerFieldReturnType: "type"},
	"FuncDefParam": {FuncDefParamFieldType: "type", FuncDefParamFieldOutType: "type"},
}
