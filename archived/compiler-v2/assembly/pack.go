package assembly

import (
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
)

func schemaIDOf(l *dialect.Lookup, name string) contract.SchemaID {
	s, _ := l.SchemaByName(name)
	return s.ID
}

func fieldNoOf(l *dialect.Lookup, schema, field string) contract.FieldNo {
	no, _ := l.FieldNo(schema, field)
	return no
}

func setField(m *contract.WireMessage, l *dialect.Lookup, schema, field string, v contract.FieldValue) {
	m.Fields = append(m.Fields, contract.Field{No: fieldNoOf(l, schema, field), Value: v})
}

// setPackedInts appends one packed repeated-varint field (V1 KPacked).
func setPackedInts(m *contract.WireMessage, l *dialect.Lookup, schema, field string, ids []uint64) {
	if len(ids) == 0 {
		return
	}
	items := make(contract.ListVal, len(ids))
	for i, id := range ids {
		items[i] = contract.IntVal(int64(id))
	}
	setField(m, l, schema, field, items)
}

func schemaOf(l *dialect.Lookup, name string) contract.WireMessage {
	return contract.WireMessage{Schema: schemaIDOf(l, name)}
}
