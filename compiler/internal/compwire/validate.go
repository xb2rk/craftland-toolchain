package compwire

import "fmt"

// EncodeCandidate validates m against schema and encodes it, failing
// closed on any field or value type the schema does not declare.
func EncodeCandidate(m *Msg, schema string) ([]byte, error) {
	if err := ValidateCandidate(m, schema); err != nil {
		return nil, err
	}
	return EncodeMsg(m, schema), nil
}

// ValidateCandidate checks every field of m against the schema's
// declared field kinds, recursively for sub-messages.
func ValidateCandidate(m *Msg, schema string) error {
	if m == nil {
		return fmt.Errorf("missing %s message", schema)
	}
	for field, values := range m.V {
		spec, known := schemaTable(schema)[field]
		if !known {
			return fmt.Errorf("unknown %s field %d", schema, field)
		}
		for _, v := range values {
			var valid bool
			switch spec.Kind {
			case KVar:
				_, valid = v.(uint64)
			case KStr:
				_, valid = v.(string)
			case KPacked:
				_, valid = v.([]uint64)
			case KOpaque:
				_, valid = v.([]byte)
			case KFixed:
				b, ok := v.([]byte)
				valid = ok && len(b) == 4
			case KMsg:
				if child, ok := v.(*Msg); ok {
					if err := ValidateCandidate(child, spec.Sub); err != nil {
						return fmt.Errorf("%s.%s: %w", schema, spec.Name, err)
					}
					valid = true
				}
			}
			if !valid {
				return fmt.Errorf("invalid %s.%s value (%T)", schema, spec.Name, v)
			}
		}
	}
	return nil
}

// FieldKey identifies one wire field by schema and field number.
type FieldKey struct {
	Schema string
	Field  int
}

// IDFields maps every ID-carrying field to its canonical ID space,
// generated from IDFieldSpaces (single source beside Schemas).
var IDFields = buildIDFields()

func buildIDFields() map[FieldKey]string {
	out := make(map[FieldKey]string, 24)
	for schema, fields := range IDFieldSpaces {
		for num, space := range fields {
			out[FieldKey{schema, num}] = space
		}
	}
	return out
}

// UnorderedFields lists collections whose element order is immaterial
// in the stock contract.
var UnorderedFields = map[FieldKey]bool{
	{"Assembly", AssemblyFieldCustomEnumData}: true, {"Assembly", AssemblyFieldCustomEventData}: true, {"Assembly", AssemblyFieldCustomAPIData}: true,
	{"TypeTree", TypeTreeFieldTypeMap}: true, {"TypeTree", TypeTreeFieldCmpProps}: true, {"TypeTree", TypeTreeFieldComponents}: true, {"TypeComp", TypeCompFieldProps}: true,
	{"Graph", GraphFieldVariables}: true, {"Graph", GraphFieldFunctions}: true,
}
