package compiler

import (
	"testing"

	wire "craftland/compiler/internal/compwire"
)

// nonIDVarFields lists numeric schema fields that are flags, counts or
// payload values rather than remappable IDs. VarValue.Int64Value is
// classified by inherited operand role in canonical.key, not idFields.
var nonIDVarFields = map[fieldKey]bool{
	{Schema: "Graph", Field: 6}:         true, // declare flags
	{Schema: "FuncCaller", Field: 6}:    true, // UseUpvalue
	{Schema: "FuncDefParam", Field: 1}:  true, // IsUpvalue
	{Schema: "VarValue", Field: 1}:      true, // IsList
	{Schema: "VarValue", Field: 4}:      true, // BoolValue payload
	{Schema: "VarValue", Field: 5}:      true, // IntValue payload
	{Schema: "VarValue", Field: 13}:     true, // IsMap
	{Schema: "VarValue", Field: 15}:     true, // IsFuncPoint
	{Schema: "VarValue", Field: 16}:     true, // IsInt64
	{Schema: "VarValue", Field: 17}:     true, // inherited-space Int64Value (see canonical.key)
	{Schema: "BigFloatValue", Field: 1}: true, // Mantissa payload
	{Schema: "BigFloatValue", Field: 2}: true, // Exponent payload
	{Schema: "UgcType", Field: 1}:       true, // Declare
	{Schema: "UgcType", Field: 8}:       true, // Attributes
	{Schema: "TypeProp", Field: 4}:      true, // Attributes
	{Schema: "CustomEvent", Field: 4}:   true, // Attribute
	{Schema: "CustomAPI", Field: 1}:     true, // Attribute
	{Schema: "CustomParam", Field: 1}:   true, // IsOut
}

// TestCanonicalIDFieldsCoverSchema guards the hand-maintained idFields
// table in canonical.go against schema drift: every numeric field in
// compwire.Schemas must be classified either as a remappable ID space
// or explicitly as a non-ID field above.
func TestCanonicalIDFieldsCoverSchema(t *testing.T) {
	for schema, fields := range wire.Schemas {
		for num, spec := range fields {
			if spec.Kind != wire.KVar && spec.Kind != wire.KPacked {
				continue
			}
			k := fieldKey{Schema: schema, Field: num}
			if _, classified := idFields[k]; classified {
				continue
			}
			if nonIDVarFields[k] {
				continue
			}
			t.Errorf("schema field %s.%d (%s) is numeric but neither in idFields nor nonIDVarFields", schema, num, spec.Name)
		}
	}
	for k := range unordered {
		spec, ok := wire.Schemas[k.Schema][k.Field]
		if !ok {
			t.Errorf("unordered entry %s.%d has no schema field", k.Schema, k.Field)
			continue
		}
		if spec.Kind != wire.KMsg && spec.Kind != wire.KPacked {
			t.Errorf("unordered entry %s.%d is not a collection field (%s)", k.Schema, k.Field, spec.Name)
		}
	}
	for k := range idFields {
		spec, ok := wire.Schemas[k.Schema][k.Field]
		if !ok {
			t.Errorf("idFields entry %s.%d has no schema field", k.Schema, k.Field)
			continue
		}
		if spec.Kind != wire.KVar && spec.Kind != wire.KPacked {
			t.Errorf("idFields entry %s.%d is not a numeric field (%s)", k.Schema, k.Field, spec.Name)
		}
		if nonIDVarFields[k] {
			t.Errorf("field %s.%d classified both as ID and non-ID", k.Schema, k.Field)
		}
	}
}
