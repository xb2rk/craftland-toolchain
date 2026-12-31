package dialect

import "testing"

func BenchmarkLookupField(b *testing.B) {
	d := &Descriptor{Name: "bench", Schemas: []SchemaSpec{{Name: "FuncCaller", Fields: []FieldSpec{
		{Name: "ID", Number: 1}, {Name: "Name", Number: 2}, {Name: "Type", Number: 3}, {Name: "ReturnType", Number: 4},
	}}}}
	l := NewLookup(d)
	b.ReportAllocs()
	for b.Loop() {
		h, ok := l.Field("FuncCaller", "Type")
		if !ok || h.Number != 3 {
			b.Fatalf("%+v %v", h, ok)
		}
	}
}
