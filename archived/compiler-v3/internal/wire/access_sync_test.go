package wire

import "testing"

// TestFieldConstantsMatchSchemas locks every named field-number
// constant in access.go to its Schemas entry (schema + number +
// field name). Schemas is the single source for wire layout; the
// constants are convenience aliases and must never drift from it
// by hand-editing one side only.
//
// Excluded: UgcTypeDeclareTuple (64) — a UgcType Declare-kind flag
// value, not a field number, so it has no Schemas entry.
func TestFieldConstantsMatchSchemas(t *testing.T) {
	cases := []struct {
		schema string
		num    int
		name   string
	}{
		{"Assembly", AssemblyFieldCustomTypeMap, "CustomTypeMap"},
		{"Assembly", AssemblyFieldCustomEnumData, "CustomEnumData"},
		{"Assembly", AssemblyFieldCustomEventData, "CustomEventData"},
		{"Assembly", AssemblyFieldCustomAPIData, "CustomAPIData"},
		{"TypeTree", TypeTreeFieldTypeMap, "TypeMap"},
		{"TypeTree", TypeTreeFieldCmpProps, "CmpProps"},
		{"TypeTree", TypeTreeFieldComponents, "Components"},
		{"UgcType", UgcTypeFieldDeclare, "Declare"},
		{"UgcType", UgcTypeFieldBaseTypeIDs, "BaseTypeIDs"},
		{"UgcType", UgcTypeFieldAcceptTypeIDs, "AcceptTypeIDs"},
		{"UgcType", UgcTypeFieldID, "ID"},
		{"UgcType", UgcTypeFieldName, "Name"},
		{"UgcType", UgcTypeFieldGenericsID, "GenericsID"},
		{"UgcType", UgcTypeFieldT0ID, "T0ID"},
		{"UgcType", UgcTypeFieldT1ID, "T1ID"},
		{"EnumType", EnumTypeFieldTypeID, "TypeID"},
		{"EnumType", EnumTypeFieldItemTypeID, "ItemTypeID"},
		{"EnumType", EnumTypeFieldItemData, "ItemData"},
		{"EnumType", EnumTypeFieldName, "Name"},
		{"EnumItem", EnumItemFieldName, "Name"},
		{"EnumItem", EnumItemFieldValue, "Value"},
		{"VarValue", VarValueFieldIsList, "IsList"},
		{"VarValue", VarValueFieldListValue, "ListValue"},
		{"VarValue", VarValueFieldFuncValue, "FuncValue"},
		{"VarValue", VarValueFieldIntValue, "IntValue"},
		{"VarValue", VarValueFieldStringValue, "StringValue"},
		{"VarValue", VarValueFieldEntityRefValue, "EntityRefValue"},
		{"VarValue", VarValueFieldLocStringValue, "LocStringValue"},
		{"VarValue", VarValueFieldIsMap, "IsMap"},
		{"VarValue", VarValueFieldMapValue, "MapValue"},
		{"VarValue", VarValueFieldIsFuncPoint, "IsFuncPoint"},
		{"VarValue", VarValueFieldIsInt64, "IsInt64"},
		{"VarValue", VarValueFieldInt64Value, "Int64Value"},
		{"VarValue", VarValueFieldBigFloatValue, "BigFloatValue"},
		{"BigFloatValue", BigFloatValueFieldMantissa, "Mantissa"},
		{"BigFloatValue", BigFloatValueFieldExponent, "Exponent"},
		{"MapValue", MapValueFieldKeys, "Keys"},
		{"MapValue", MapValueFieldValues, "Values"},
		{"Graph", GraphFieldID, "ID"},
		{"Graph", GraphFieldRules, "Rules"},
		{"Graph", GraphFieldVariables, "Variables"},
		{"Graph", GraphFieldFunctions, "Functions"},
		{"Graph", GraphFieldName, "Name"},
		{"Graph", GraphFieldDeclare, "declare"},
		{"Rule", RuleFieldEventType, "EventType"},
		{"Rule", RuleFieldCallerData, "CallerData"},
		{"VarDef", VarDefFieldID, "ID"},
		{"VarDef", VarDefFieldName, "Name"},
		{"VarDef", VarDefFieldTypeID, "TypeID"},
		{"VarDef", VarDefFieldValue, "Value"},
		{"FuncCaller", FuncCallerFieldID, "ID"},
		{"FuncCaller", FuncCallerFieldName, "Name"},
		{"FuncCaller", FuncCallerFieldType, "Type"},
		{"FuncCaller", FuncCallerFieldParams, "Params"},
		{"FuncCaller", FuncCallerFieldSubCallerData, "SubCallerData"},
		{"FuncCaller", FuncCallerFieldUseUpvalue, "UseUpvalue"},
		{"FuncCaller", FuncCallerFieldParamTypes, "ParamTypes"},
		{"FuncCaller", FuncCallerFieldDefParamInfos, "DefParamInfos"},
		{"FuncCaller", FuncCallerFieldReturnType, "ReturnType"},
		{"FuncDefParam", FuncDefParamFieldIsUpvalue, "IsUpvalue"},
		{"FuncDefParam", FuncDefParamFieldType, "Type"},
		{"FuncDefParam", FuncDefParamFieldOutType, "OutType"},
		{"TypeProp", TypePropFieldID, "ID"},
		{"TypeProp", TypePropFieldType, "Type"},
		{"TypeProp", TypePropFieldName, "Name"},
		{"TypeComp", TypeCompFieldID, "ID"},
		{"TypeComp", TypeCompFieldProps, "Props"},
		{"TypeComp", TypeCompFieldAddables, "Addables"},
		{"TypeComp", TypeCompFieldMutuallyExclusives, "MutuallyExclusives"},
		{"CustomEvent", CustomEventFieldID, "ID"},
		{"CustomEvent", CustomEventFieldArgsType, "ArgsType"},
		{"CustomAPI", CustomAPIFieldAttribute, "Attribute"},
		{"CustomAPI", CustomAPIFieldID, "ID"},
		{"CustomAPI", CustomAPIFieldReturnType, "ReturnType"},
		{"CustomParam", CustomParamFieldType, "Type"},
	}
	for _, tc := range cases {
		spec, ok := Schemas[tc.schema][tc.num]
		if !ok {
			t.Errorf("%s field %d: no Schemas entry", tc.schema, tc.num)
			continue
		}
		if spec.Name != tc.name {
			t.Errorf("%s field %d: Schemas name %q, constant aliases %q", tc.schema, tc.num, spec.Name, tc.name)
		}
	}
}
