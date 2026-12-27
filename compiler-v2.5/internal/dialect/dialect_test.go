package dialect

import "testing"

func TestLookup_FieldAndOpcode(t *testing.T) {
	d := &Descriptor{
		Name:    "test",
		Schemas: []SchemaSpec{{Name: "FuncCaller", Fields: []FieldSpec{{Name: "ID", Number: 1}, {Name: "Name", Number: 2}}}},
		Opcodes: []OpcodeSpec{{Name: "CodeBlock", Code: 1001}},
	}
	l := NewLookup(d)
	h, ok := l.Field("FuncCaller", "ID")
	if !ok || h.Number != 1 || h.Schema != "FuncCaller" || h.Field != "ID" {
		t.Fatalf("field: %+v %v", h, ok)
	}
	if _, ok := l.Field("FuncCaller", "Missing"); ok {
		t.Fatalf("expected missing field")
	}
	code, ok := l.Opcode("CodeBlock")
	if !ok || code != 1001 {
		t.Fatalf("opcode: %v %v", code, ok)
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
