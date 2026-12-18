package compiler

import (
	"testing"

	wire "craftland/compiler/internal/compwire"
)

// nonIDVarFields lists numeric schema fields that are flags, counts or
// payload values rather than remappable IDs. VarValue.Int64Value is
// classified by inherited operand role in canonical.key, not idFields.
var nonIDVarFields = map[fieldKey]bool{
	{"Graph", 6}:         true, // declare flags
	{"FuncCaller", 6}:    true, // UseUpvalue
	{"FuncDefParam", 1}:  true, // IsUpvalue
	{"VarValue", 1}:      true, // IsList
	{"VarValue", 4}:      true, // BoolValue payload
	{"VarValue", 5}:      true, // IntValue payload
	{"VarValue", 13}:     true, // IsMap
	{"VarValue", 15}:     true, // IsFuncPoint
	{"VarValue", 16}:     true, // IsInt64
	{"VarValue", 17}:     true, // inherited-space Int64Value (see canonical.key)
	{"BigFloatValue", 1}: true, // Mantissa payload
	{"BigFloatValue", 2}: true, // Exponent payload
	{"UgcType", 1}:       true, // Declare
	{"UgcType", 8}:       true, // Attributes
	{"TypeProp", 4}:      true, // Attributes
	{"CustomEvent", 4}:   true, // Attribute
	{"CustomAPI", 1}:     true, // Attribute
	{"CustomParam", 1}:   true, // IsOut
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
			k := fieldKey{schema, num}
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
		spec, ok := wire.Schemas[k.schema][k.field]
		if !ok {
			t.Errorf("unordered entry %s.%d has no schema field", k.schema, k.field)
			continue
		}
		if spec.Kind != wire.KMsg && spec.Kind != wire.KPacked {
			t.Errorf("unordered entry %s.%d is not a collection field (%s)", k.schema, k.field, spec.Name)
		}
	}
	for k := range idFields {
		spec, ok := wire.Schemas[k.schema][k.field]
		if !ok {
			t.Errorf("idFields entry %s.%d has no schema field", k.schema, k.field)
			continue
		}
		if spec.Kind != wire.KVar && spec.Kind != wire.KPacked {
			t.Errorf("idFields entry %s.%d is not a numeric field (%s)", k.schema, k.field, spec.Name)
		}
		if nonIDVarFields[k] {
			t.Errorf("field %s.%d classified both as ID and non-ID", k.schema, k.field)
		}
	}
}
