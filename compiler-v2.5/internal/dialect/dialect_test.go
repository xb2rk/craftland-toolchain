package dialect

import "testing"

func TestLookup_FieldAndOpcode(t *testing.T) {
	d := &Descriptor{
		Name: "test",
		Schemas: []SchemaSpec{{Name: "FuncCaller", Fields: []FieldSpec{
			{Name: "ID", Number: 1}, {Name: "Name", Number: 2}, {Name: "Type", Number: 3},
		}}},
		Opcodes: []OpcodeSpec{{Name: "CodeBlock", Code: 1001}},
	}
	l := NewLookup(d)

	cases := []struct {
		schema SchemaID
		field  FieldName
		want   uint32
		ok     bool
	}{
		{"FuncCaller", "ID", 1, true},
		{"FuncCaller", "Name", 2, true},
		{"FuncCaller", "Missing", 0, false},
		{"MissingSchema", "ID", 0, false},
	}
	for _, tc := range cases {
		h, ok := l.Field(tc.schema, tc.field)
		if ok != tc.ok || h.Number != tc.want {
			t.Fatalf("Field(%q,%q)=(%+v,%v) want num=%d ok=%v", tc.schema, tc.field, h, ok, tc.want, tc.ok)
		}
	}
	if h, ok := l.Field("FuncCaller", "ID"); !ok || h.IsZero() {
		t.Fatalf("valid handle should not be zero: %+v %v", h, ok)
	}

	code, ok := l.Opcode("CodeBlock")
	if !ok || code != 1001 {
		t.Fatalf("opcode: %v %v", code, ok)
	}
	if _, ok := l.Opcode("Nope"); ok {
		t.Fatalf("missing opcode should not be found")
	}
}

func TestDescriptorDigest_Deterministic(t *testing.T) {
	d1 := &Descriptor{Name: "d", Schemas: []SchemaSpec{{Name: "S", Fields: []FieldSpec{{Name: "A", Number: 1}}}}}
	d2 := &Descriptor{Name: "d", Schemas: []SchemaSpec{{Name: "S", Fields: []FieldSpec{{Name: "A", Number: 1}}}}}
	d3 := &Descriptor{Name: "d", Schemas: []SchemaSpec{{Name: "S", Fields: []FieldSpec{{Name: "A", Number: 2}}}}}
	if d1.Digest() != d2.Digest() {
		t.Fatalf("same descriptor should have same digest")
	}
	if d1.Digest() == d3.Digest() {
		t.Fatalf("different descriptor should have different digest")
	}
}

func TestScalarKind_String(t *testing.T) {
	cases := map[ScalarKind]string{
		ScalarInt: "int", ScalarFloat: "float", ScalarBool: "bool", ScalarString: "string",
		ScalarEntity: "entity", ScalarNil: "nil", ScalarObject: "object", ScalarList: "List", ScalarMap: "Map", ScalarUnknown: "unknown",
	}
	for k, want := range cases {
		if got := k.String(); got != want {
			t.Fatalf("ScalarKind(%d)=%q want %q", k, got, want)
		}
	}
}
