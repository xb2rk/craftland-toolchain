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

func TestDescriptorValidate(t *testing.T) {
	valid := &Descriptor{Name: "ob56", Schemas: []SchemaSpec{{Name: "S", Fields: []FieldSpec{{Name: "A", Number: 1}, {Name: "B", Number: 2}}}}, Opcodes: []OpcodeSpec{{Name: "Op", Code: 7}}}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid descriptor: %v", err)
	}
	bad := map[string]*Descriptor{
		"nil":          nil,
		"dup schema":   {Schemas: []SchemaSpec{{Name: "S"}, {Name: "S"}}},
		"empty schema": {Schemas: []SchemaSpec{{Name: ""}}},
		"dup field":    {Schemas: []SchemaSpec{{Name: "S", Fields: []FieldSpec{{Name: "A", Number: 1}, {Name: "A", Number: 2}}}}},
		"dup number":   {Schemas: []SchemaSpec{{Name: "S", Fields: []FieldSpec{{Name: "A", Number: 1}, {Name: "B", Number: 1}}}}},
		"dup opcode":   {Opcodes: []OpcodeSpec{{Name: "Op", Code: 1}, {Name: "Op", Code: 2}}},
		"empty opcode": {Opcodes: []OpcodeSpec{{Name: "", Code: 1}}},
	}
	for name, d := range bad {
		if err := d.Validate(); err == nil {
			t.Fatalf("%s: expected validation error", name)
		}
	}
}

func TestBuiltinTypeTable(t *testing.T) {
	seen := map[string]bool{}
	for _, b := range AllBuiltins() {
		if b.Name() == "" || seen[b.Name()] {
			t.Fatalf("builtin %d name %q empty or duplicate", int(b), b.Name())
		}
		seen[b.Name()] = true
		byName, ok := BuiltinByName(b.Name())
		if !ok || byName != b {
			t.Fatalf("round trip %q: %v %v", b.Name(), byName, ok)
		}
	}
	// Pinned values are the OB56 ABI pins (validated against the wave).
	pins := map[BuiltinType]uint64{
		BuiltinObject: 0, BuiltinBool: 2, BuiltinInt: 3, BuiltinFloat: 4,
		BuiltinString: 5, BuiltinInt64: 108, BuiltinColor: 87,
		BuiltinTypeType: 1027, BuiltinBigFloat: 69, BuiltinVector3: 6,
		BuiltinVector2: 159, BuiltinProperty: 180, BuiltinEventID: 358,
		BuiltinScriptID: 286, BuiltinStaticScriptID: 287, BuiltinComponent: 164,
		BuiltinList: 1, BuiltinMap: 216,
	}
	for bt, want := range pins {
		got, ok := bt.WirePin()
		if !ok || got != want {
			t.Fatalf("%s pin=%d,%v want %d", bt.Name(), got, ok, want)
		}
	}
	if _, ok := BuiltinNumber.WirePin(); ok {
		t.Fatalf("Number is an alias, not a pinned wire type")
	}
	if !BuiltinInt.Required() || BuiltinColor.Required() {
		t.Fatalf("required flags wrong")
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
