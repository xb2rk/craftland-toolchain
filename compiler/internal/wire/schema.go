package wire

import (
	"fmt"
	"slices"
)

// MessageKind identifies a wire message type. The set mirrors the
// stock compiler's protobuf layout (V3 Schemas table, cross-checked
// against V1 compwire field constants).
type MessageKind uint8

const (
	MsgUnknown MessageKind = iota
	MsgGraph
	MsgRule
	MsgVarDef
	MsgFuncCaller
	MsgFuncDefParam
	MsgVarValue
	MsgBigFloatValue
	MsgMapValue
	MsgAssembly
	MsgTypeTree
	MsgUgcType
	MsgTypeProp
	MsgTypeComp
	MsgEnumType
	MsgEnumItem
	MsgCustomEvent
	MsgCustomAPI
	MsgCustomParam
)

var messageKindNames = map[MessageKind]string{
	MsgGraph: "Graph", MsgRule: "Rule", MsgVarDef: "VarDef",
	MsgFuncCaller: "FuncCaller", MsgFuncDefParam: "FuncDefParam",
	MsgVarValue: "VarValue", MsgBigFloatValue: "BigFloatValue",
	MsgMapValue: "MapValue", MsgAssembly: "Assembly",
	MsgTypeTree: "TypeTree", MsgUgcType: "UgcType",
	MsgTypeProp: "TypeProp", MsgTypeComp: "TypeComp",
	MsgEnumType: "EnumType", MsgEnumItem: "EnumItem",
	MsgCustomEvent: "CustomEvent", MsgCustomAPI: "CustomAPI",
	MsgCustomParam: "CustomParam",
}

// String returns the schema name of the kind, or "Unknown".
func (k MessageKind) String() string {
	if name, ok := messageKindNames[k]; ok {
		return name
	}
	return "Unknown"
}

// Field is a typed handle to one field of one message kind.
// Handles are compared and used as map keys; the numeric field
// number is unexported so producers cannot spell numbers by hand.
// Constructing a Field from a literal number is possible only
// inside this package (the schema table below).
type Field struct {
	msg MessageKind
	num int
}

// Message returns the kind this field belongs to.
func (f Field) Message() MessageKind { return f.msg }

// Num returns the protobuf field number.
func (f Field) Num() int { return f.num }

// String renders the handle for diagnostics, e.g. "Graph.Name".
func (f Field) String() string {
	if spec, ok := specByField[f]; ok {
		return spec.Name
	}
	return fmt.Sprintf("%s#%d", f.msg, f.num)
}

// FieldKind is the wire shape a schema field expects.
type FieldKind uint8

const (
	KindVarint FieldKind = iota
	KindString
	KindMessage
	KindPacked
	KindFixed
	KindOpaque
)

// FieldSpec is the schema row for one field: its handle, display
// name (for diagnostics/goldens only — never for lookup), wire
// kind, and sub-message kind for KindMessage.
type FieldSpec struct {
	Field Field
	Name  string
	Kind  FieldKind
	Sub   MessageKind
}

// IDSpace classifies the numeric IDs a field carries (V1
// compwire IDFieldSpaces, beside Schemas for the same reason:
// the graphRow dependency visit and the Phase 6 comparator read
// spaces from this table, never from hand-copied field numbers).
type IDSpace string

const (
	IDSpaceType  IDSpace = "type"
	IDSpaceProp  IDSpace = "owner.property"
	IDSpaceEvent IDSpace = "event"
	IDSpaceAPI   IDSpace = "api"
)

// idFieldSpaces is the single ID-space classification table.
// Only numeric fields carrying IDs appear here.
var idFieldSpaces = map[Field]IDSpace{
	UgcType_BaseTypeIDs:         IDSpaceType,
	UgcType_AcceptTypeIDs:       IDSpaceType,
	UgcType_ID:                  IDSpaceType,
	UgcType_GenericsID:          IDSpaceType,
	UgcType_T0ID:                IDSpaceType,
	UgcType_T1ID:                IDSpaceType,
	TypeProp_ID:                 IDSpaceProp,
	TypeProp_Type:               IDSpaceType,
	TypeComp_ID:                 IDSpaceType,
	TypeComp_Props:              IDSpaceProp,
	TypeComp_Addables:           IDSpaceType,
	TypeComp_MutuallyExclusives: IDSpaceType,
	EnumType_TypeID:             IDSpaceType,
	EnumType_ItemTypeID:         IDSpaceType,
	CustomEvent_ID:              IDSpaceEvent,
	CustomEvent_ArgsType:        IDSpaceType,
	CustomAPI_ID:                IDSpaceAPI,
	CustomAPI_ReturnType:        IDSpaceType,
	CustomParam_Type:            IDSpaceType,
	VarDef_TypeID:               IDSpaceType,
	Rule_EventType:              IDSpaceEvent,
	FuncCaller_Type:             IDSpaceAPI,
	FuncCaller_ParamTypes:       IDSpaceType,
	FuncCaller_ReturnType:       IDSpaceType,
	FuncDefParam_Type:           IDSpaceType,
	FuncDefParam_OutType:        IDSpaceType,
}

// IDSpaceOf returns the ID space carried by f, or false when f
// carries no IDs (or is not a registered field).
func IDSpaceOf(f Field) (IDSpace, bool) {
	space, ok := idFieldSpaces[f]
	return space, ok
}

// Field handles, one per schema field. Naming mirrors the schema
// names (Message_Field) so goldens and diagnostics read the same.
var (
	Graph_ID        = Field{MsgGraph, 1}
	Graph_Rules     = Field{MsgGraph, 2}
	Graph_Variables = Field{MsgGraph, 3}
	Graph_Functions = Field{MsgGraph, 4}
	Graph_Name      = Field{MsgGraph, 5}
	Graph_Declare   = Field{MsgGraph, 6}

	Rule_EventType  = Field{MsgRule, 1}
	Rule_CallerData = Field{MsgRule, 2}

	VarDef_ID     = Field{MsgVarDef, 1}
	VarDef_Name   = Field{MsgVarDef, 2}
	VarDef_TypeID = Field{MsgVarDef, 3}
	VarDef_Value  = Field{MsgVarDef, 4}

	FuncCaller_ID            = Field{MsgFuncCaller, 1}
	FuncCaller_Name          = Field{MsgFuncCaller, 2}
	FuncCaller_Type          = Field{MsgFuncCaller, 3}
	FuncCaller_Params        = Field{MsgFuncCaller, 4}
	FuncCaller_SubCallerData = Field{MsgFuncCaller, 5}
	FuncCaller_UseUpvalue    = Field{MsgFuncCaller, 6}
	FuncCaller_ParamTypes    = Field{MsgFuncCaller, 7}
	FuncCaller_DefParamInfos = Field{MsgFuncCaller, 8}
	FuncCaller_ReturnType    = Field{MsgFuncCaller, 9}

	FuncDefParam_IsUpvalue = Field{MsgFuncDefParam, 1}
	FuncDefParam_Type      = Field{MsgFuncDefParam, 2}
	FuncDefParam_OutType   = Field{MsgFuncDefParam, 3}

	VarValue_IsList          = Field{MsgVarValue, 1}
	VarValue_ListValue       = Field{MsgVarValue, 2}
	VarValue_FuncValue       = Field{MsgVarValue, 3}
	VarValue_BoolValue       = Field{MsgVarValue, 4}
	VarValue_IntValue        = Field{MsgVarValue, 5}
	VarValue_FloatValue      = Field{MsgVarValue, 6}
	VarValue_StringValue     = Field{MsgVarValue, 7}
	VarValue_Vector3Value    = Field{MsgVarValue, 8}
	VarValue_EntityRefValue  = Field{MsgVarValue, 9}
	VarValue_QuaternionValue = Field{MsgVarValue, 10}
	VarValue_Vector2Value    = Field{MsgVarValue, 11}
	VarValue_LocStringValue  = Field{MsgVarValue, 12}
	VarValue_IsMap           = Field{MsgVarValue, 13}
	VarValue_MapValue        = Field{MsgVarValue, 14}
	VarValue_IsFuncPoint     = Field{MsgVarValue, 15}
	VarValue_IsInt64         = Field{MsgVarValue, 16}
	VarValue_Int64Value      = Field{MsgVarValue, 17}
	VarValue_BigFloatValue   = Field{MsgVarValue, 18}

	BigFloatValue_Mantissa = Field{MsgBigFloatValue, 1}
	BigFloatValue_Exponent = Field{MsgBigFloatValue, 2}

	MapValue_Keys   = Field{MsgMapValue, 1}
	MapValue_Values = Field{MsgMapValue, 2}

	Assembly_CustomTypeMap      = Field{MsgAssembly, 1}
	Assembly_CustomEnumData     = Field{MsgAssembly, 2}
	Assembly_CustomEventData    = Field{MsgAssembly, 3}
	Assembly_CustomAPIData      = Field{MsgAssembly, 4}
	Assembly_OriginalScriptPath = Field{MsgAssembly, 5}

	TypeTree_TypeMap    = Field{MsgTypeTree, 1}
	TypeTree_CmpProps   = Field{MsgTypeTree, 2}
	TypeTree_Components = Field{MsgTypeTree, 3}

	UgcType_Declare       = Field{MsgUgcType, 1}
	UgcType_BaseTypeIDs   = Field{MsgUgcType, 2}
	UgcType_AcceptTypeIDs = Field{MsgUgcType, 3}
	UgcType_ID            = Field{MsgUgcType, 4}
	UgcType_Name          = Field{MsgUgcType, 5}
	UgcType_GenericsID    = Field{MsgUgcType, 6}
	UgcType_T0ID          = Field{MsgUgcType, 7}
	UgcType_Attributes    = Field{MsgUgcType, 8}
	UgcType_T1ID          = Field{MsgUgcType, 9}

	TypeProp_ID           = Field{MsgTypeProp, 1}
	TypeProp_Type         = Field{MsgTypeProp, 2}
	TypeProp_DefaultValue = Field{MsgTypeProp, 3}
	TypeProp_Attributes   = Field{MsgTypeProp, 4}
	TypeProp_Name         = Field{MsgTypeProp, 5}

	TypeComp_ID                 = Field{MsgTypeComp, 1}
	TypeComp_Props              = Field{MsgTypeComp, 2}
	TypeComp_Addables           = Field{MsgTypeComp, 3}
	TypeComp_MutuallyExclusives = Field{MsgTypeComp, 4}

	EnumType_TypeID     = Field{MsgEnumType, 1}
	EnumType_ItemTypeID = Field{MsgEnumType, 2}
	EnumType_ItemData   = Field{MsgEnumType, 3}
	EnumType_Name       = Field{MsgEnumType, 4}

	EnumItem_Name  = Field{MsgEnumItem, 1}
	EnumItem_Value = Field{MsgEnumItem, 2}

	CustomEvent_ID        = Field{MsgCustomEvent, 1}
	CustomEvent_Name      = Field{MsgCustomEvent, 2}
	CustomEvent_ArgsType  = Field{MsgCustomEvent, 3}
	CustomEvent_Attribute = Field{MsgCustomEvent, 4}
	CustomEvent_ArgsName  = Field{MsgCustomEvent, 5}

	CustomAPI_Attribute  = Field{MsgCustomAPI, 1}
	CustomAPI_ID         = Field{MsgCustomAPI, 2}
	CustomAPI_Name       = Field{MsgCustomAPI, 3}
	CustomAPI_Args       = Field{MsgCustomAPI, 4}
	CustomAPI_ReturnType = Field{MsgCustomAPI, 5}

	CustomParam_IsOut = Field{MsgCustomParam, 1}
	CustomParam_Type  = Field{MsgCustomParam, 2}
	CustomParam_Name  = Field{MsgCustomParam, 3}
)

// Schemas is the single schema table: message kind -> field specs
// sorted by field number (sorted at init). This is the most
// protocol-sensitive data in the compiler: a renumbered field
// here silently changes decode/encode everywhere, which is why
// the table is data in one place, validated at init, and pinned
// by golden round-trip tests.
var Schemas = map[MessageKind][]FieldSpec{
	MsgGraph: {
		{Graph_ID, "Graph.ID", KindString, MsgUnknown},
		{Graph_Rules, "Graph.Rules", KindMessage, MsgRule},
		{Graph_Variables, "Graph.Variables", KindMessage, MsgVarDef},
		{Graph_Functions, "Graph.Functions", KindMessage, MsgFuncCaller},
		{Graph_Name, "Graph.Name", KindString, MsgUnknown},
		{Graph_Declare, "Graph.declare", KindVarint, MsgUnknown},
	},
	MsgRule: {
		{Rule_EventType, "Rule.EventType", KindVarint, MsgUnknown},
		{Rule_CallerData, "Rule.CallerData", KindMessage, MsgFuncCaller},
	},
	MsgVarDef: {
		{VarDef_ID, "VarDef.ID", KindString, MsgUnknown},
		{VarDef_Name, "VarDef.Name", KindString, MsgUnknown},
		{VarDef_TypeID, "VarDef.TypeID", KindVarint, MsgUnknown},
		{VarDef_Value, "VarDef.Value", KindMessage, MsgVarValue},
	},
	MsgFuncCaller: {
		{FuncCaller_ID, "FuncCaller.ID", KindString, MsgUnknown},
		{FuncCaller_Name, "FuncCaller.Name", KindString, MsgUnknown},
		{FuncCaller_Type, "FuncCaller.Type", KindVarint, MsgUnknown},
		{FuncCaller_Params, "FuncCaller.Params", KindMessage, MsgVarValue},
		{FuncCaller_SubCallerData, "FuncCaller.SubCallerData", KindMessage, MsgFuncCaller},
		{FuncCaller_UseUpvalue, "FuncCaller.UseUpvalue", KindVarint, MsgUnknown},
		{FuncCaller_ParamTypes, "FuncCaller.ParamTypes", KindPacked, MsgUnknown},
		{FuncCaller_DefParamInfos, "FuncCaller.DefParamInfos", KindMessage, MsgFuncDefParam},
		{FuncCaller_ReturnType, "FuncCaller.ReturnType", KindVarint, MsgUnknown},
	},
	MsgFuncDefParam: {
		{FuncDefParam_IsUpvalue, "FuncDefParam.IsUpvalue", KindVarint, MsgUnknown},
		{FuncDefParam_Type, "FuncDefParam.Type", KindVarint, MsgUnknown},
		{FuncDefParam_OutType, "FuncDefParam.OutType", KindVarint, MsgUnknown},
	},
	MsgVarValue: {
		{VarValue_IsList, "VarValue.IsList", KindVarint, MsgUnknown},
		{VarValue_ListValue, "VarValue.ListValue", KindMessage, MsgVarValue},
		{VarValue_FuncValue, "VarValue.FuncValue", KindMessage, MsgFuncCaller},
		{VarValue_BoolValue, "VarValue.BoolValue", KindVarint, MsgUnknown},
		{VarValue_IntValue, "VarValue.IntValue", KindVarint, MsgUnknown},
		{VarValue_FloatValue, "VarValue.FloatValue", KindFixed, MsgUnknown},
		{VarValue_StringValue, "VarValue.StringValue", KindString, MsgUnknown},
		{VarValue_Vector3Value, "VarValue.Vector3Value", KindOpaque, MsgUnknown},
		{VarValue_EntityRefValue, "VarValue.EntityRefValue", KindString, MsgUnknown},
		{VarValue_QuaternionValue, "VarValue.QuaternionValue", KindOpaque, MsgUnknown},
		{VarValue_Vector2Value, "VarValue.Vector2Value", KindOpaque, MsgUnknown},
		{VarValue_LocStringValue, "VarValue.LocStringValue", KindString, MsgUnknown},
		{VarValue_IsMap, "VarValue.IsMap", KindVarint, MsgUnknown},
		{VarValue_MapValue, "VarValue.MapValue", KindMessage, MsgMapValue},
		{VarValue_IsFuncPoint, "VarValue.IsFuncPoint", KindVarint, MsgUnknown},
		{VarValue_IsInt64, "VarValue.IsInt64", KindVarint, MsgUnknown},
		{VarValue_Int64Value, "VarValue.Int64Value", KindVarint, MsgUnknown},
		{VarValue_BigFloatValue, "VarValue.BigFloatValue", KindMessage, MsgBigFloatValue},
	},
	MsgBigFloatValue: {
		{BigFloatValue_Mantissa, "BigFloatValue.Mantissa", KindVarint, MsgUnknown},
		{BigFloatValue_Exponent, "BigFloatValue.Exponent", KindVarint, MsgUnknown},
	},
	MsgMapValue: {
		{MapValue_Keys, "MapValue.Keys", KindMessage, MsgVarValue},
		{MapValue_Values, "MapValue.Values", KindMessage, MsgVarValue},
	},
	MsgAssembly: {
		{Assembly_CustomTypeMap, "Assembly.CustomTypeMap", KindMessage, MsgTypeTree},
		{Assembly_CustomEnumData, "Assembly.CustomEnumData", KindMessage, MsgEnumType},
		{Assembly_CustomEventData, "Assembly.CustomEventData", KindMessage, MsgCustomEvent},
		{Assembly_CustomAPIData, "Assembly.CustomAPIData", KindMessage, MsgCustomAPI},
		{Assembly_OriginalScriptPath, "Assembly.OriginalScriptPath", KindString, MsgUnknown},
	},
	MsgTypeTree: {
		{TypeTree_TypeMap, "TypeTree.TypeMap", KindMessage, MsgUgcType},
		{TypeTree_CmpProps, "TypeTree.CmpProps", KindMessage, MsgTypeProp},
		{TypeTree_Components, "TypeTree.Components", KindMessage, MsgTypeComp},
	},
	MsgUgcType: {
		{UgcType_Declare, "UgcType.Declare", KindVarint, MsgUnknown},
		{UgcType_BaseTypeIDs, "UgcType.BaseTypeIDs", KindPacked, MsgUnknown},
		{UgcType_AcceptTypeIDs, "UgcType.AcceptTypeIDs", KindPacked, MsgUnknown},
		{UgcType_ID, "UgcType.ID", KindVarint, MsgUnknown},
		{UgcType_Name, "UgcType.Name", KindString, MsgUnknown},
		{UgcType_GenericsID, "UgcType.GenericsID", KindVarint, MsgUnknown},
		{UgcType_T0ID, "UgcType.T0ID", KindVarint, MsgUnknown},
		{UgcType_Attributes, "UgcType.Attributes", KindVarint, MsgUnknown},
		{UgcType_T1ID, "UgcType.T1ID", KindVarint, MsgUnknown},
	},
	MsgTypeProp: {
		{TypeProp_ID, "TypeProp.ID", KindVarint, MsgUnknown},
		{TypeProp_Type, "TypeProp.Type", KindVarint, MsgUnknown},
		{TypeProp_DefaultValue, "TypeProp.DefaultValue", KindMessage, MsgVarValue},
		{TypeProp_Attributes, "TypeProp.Attributes", KindVarint, MsgUnknown},
		{TypeProp_Name, "TypeProp.Name", KindString, MsgUnknown},
	},
	MsgTypeComp: {
		{TypeComp_ID, "TypeComp.ID", KindVarint, MsgUnknown},
		{TypeComp_Props, "TypeComp.Props", KindPacked, MsgUnknown},
		{TypeComp_Addables, "TypeComp.Addables", KindPacked, MsgUnknown},
		{TypeComp_MutuallyExclusives, "TypeComp.MutuallyExclusives", KindPacked, MsgUnknown},
	},
	MsgEnumType: {
		{EnumType_TypeID, "EnumType.TypeID", KindVarint, MsgUnknown},
		{EnumType_ItemTypeID, "EnumType.ItemTypeID", KindVarint, MsgUnknown},
		{EnumType_ItemData, "EnumType.ItemData", KindMessage, MsgEnumItem},
		{EnumType_Name, "EnumType.Name", KindString, MsgUnknown},
	},
	MsgEnumItem: {
		{EnumItem_Name, "EnumItem.Name", KindString, MsgUnknown},
		{EnumItem_Value, "EnumItem.Value", KindMessage, MsgVarValue},
	},
	MsgCustomEvent: {
		{CustomEvent_ID, "CustomEvent.ID", KindVarint, MsgUnknown},
		{CustomEvent_Name, "CustomEvent.Name", KindString, MsgUnknown},
		{CustomEvent_ArgsType, "CustomEvent.ArgsType", KindPacked, MsgUnknown},
		{CustomEvent_Attribute, "CustomEvent.Attribute", KindVarint, MsgUnknown},
		{CustomEvent_ArgsName, "CustomEvent.ArgsName", KindString, MsgUnknown},
	},
	MsgCustomAPI: {
		{CustomAPI_Attribute, "CustomAPI.Attribute", KindVarint, MsgUnknown},
		{CustomAPI_ID, "CustomAPI.ID", KindVarint, MsgUnknown},
		{CustomAPI_Name, "CustomAPI.Name", KindString, MsgUnknown},
		{CustomAPI_Args, "CustomAPI.Args", KindMessage, MsgCustomParam},
		{CustomAPI_ReturnType, "CustomAPI.ReturnType", KindVarint, MsgUnknown},
	},
	MsgCustomParam: {
		{CustomParam_IsOut, "CustomParam.IsOut", KindVarint, MsgUnknown},
		{CustomParam_Type, "CustomParam.Type", KindVarint, MsgUnknown},
		{CustomParam_Name, "CustomParam.Name", KindString, MsgUnknown},
	},
}

var (
	specByField = map[Field]FieldSpec{}
	specByNum   = map[MessageKind]map[int]FieldSpec{}
)

// init sorts each kind's specs by field number and validates the
// whole table, failing fast on programmer error (duplicate
// numbers, handle/kind mismatch, dangling sub-message kinds).
// The table is data; a schema edit that breaks an invariant
// should explode at startup, not corrupt bytes downstream.
func init() {
	for kind, specs := range Schemas {
		if kind == MsgUnknown {
			panic("wire: schema registered for MsgUnknown")
		}
		slices.SortFunc(specs, func(a, b FieldSpec) int { return a.Field.num - b.Field.num })
		Schemas[kind] = specs
		byNum := map[int]FieldSpec{}
		for _, spec := range specs {
			if spec.Field.msg != kind {
				panic(fmt.Sprintf("wire: field %s registered under wrong kind %s", spec.Field, kind))
			}
			if spec.Field.num <= 0 {
				panic(fmt.Sprintf("wire: field %s has non-positive number %d", spec.Field, spec.Field.num))
			}
			if _, dup := byNum[spec.Field.num]; dup {
				panic(fmt.Sprintf("wire: duplicate field number %d in %s", spec.Field.num, kind))
			}
			if _, dup := specByField[spec.Field]; dup {
				panic(fmt.Sprintf("wire: duplicate field handle %s", spec.Field))
			}
			if spec.Kind == KindMessage {
				if _, ok := Schemas[spec.Sub]; !ok || spec.Sub == MsgUnknown {
					panic(fmt.Sprintf("wire: field %s sub-kind %s has no schema", spec.Field, spec.Sub))
				}
			}
			byNum[spec.Field.num] = spec
			specByField[spec.Field] = spec
		}
		specByNum[kind] = byNum
	}
}

func specOf(f Field) (FieldSpec, bool) {
	spec, ok := specByField[f]
	return spec, ok
}

func specAtNum(kind MessageKind, num int) (FieldSpec, bool) {
	byNum, ok := specByNum[kind]
	if !ok {
		return FieldSpec{}, false
	}
	spec, ok := byNum[num]
	return spec, ok
}
