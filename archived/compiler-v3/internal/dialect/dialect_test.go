package dialect

import "testing"

func TestLookup_Opcode(t *testing.T) {
	d := &Descriptor{
		Name:    "test",
		Opcodes: []OpcodeSpec{{Name: "CodeBlock", Code: 1011}},
	}
	l := NewLookup(d)
	code, ok := l.Opcode("CodeBlock")
	if !ok || code != 1011 {
		t.Fatalf("opcode: %v %v", code, ok)
	}
	if _, ok := l.Opcode("Nope"); ok {
		t.Fatalf("missing opcode should not be found")
	}
	if _, ok := NewLookup(nil).Opcode("CodeBlock"); ok {
		t.Fatalf("nil descriptor lookup must miss")
	}
}

func TestOB56DescriptorOpcodes(t *testing.T) {
	d := OB56Descriptor()
	if err := d.Validate(); err != nil {
		t.Fatalf("OB56 descriptor invalid: %v", err)
	}
	l := NewLookup(d)
	for _, name := range RequiredOpcodes {
		if _, ok := l.Opcode(name); !ok {
			t.Fatalf("required opcode %q missing from OB56 table", name)
		}
	}
	// Spot-check pinned codes (V1 bind/opcodes.go).
	pins := map[OpcodeName]int64{
		OpDefLocalVar: 2004, OpProcessCtlReturn: 1006, OpCodeBlock: 1011,
		OpInvokeLocalFunc: 1014, OpCompare: 1060, OpArithmetic: 1061,
		OpThisEntity: 10000, OpGlobalEntity: 10002,
	}
	for name, want := range pins {
		code, ok := l.Opcode(name)
		if !ok || code != want {
			t.Fatalf("%s=%d,%v want %d", name, code, ok, want)
		}
	}
}

func TestDescriptorDigest_Deterministic(t *testing.T) {
	d1 := &Descriptor{Name: "d", Opcodes: []OpcodeSpec{{Name: "Op", Code: 1}}}
	d2 := &Descriptor{Name: "d", Opcodes: []OpcodeSpec{{Name: "Op", Code: 1}}}
	d3 := &Descriptor{Name: "d", Opcodes: []OpcodeSpec{{Name: "Op", Code: 2}}}
	if d1.Digest() != d2.Digest() {
		t.Fatalf("same descriptor should have same digest")
	}
	if d1.Digest() == d3.Digest() {
		t.Fatalf("different descriptor should have different digest")
	}
	if OB56Descriptor().Digest() == d1.Digest() {
		t.Fatalf("OB56 descriptor must digest differently from toy descriptor")
	}
}

func TestDescriptorValidate(t *testing.T) {
	valid := &Descriptor{Name: "ob56", Opcodes: []OpcodeSpec{{Name: "Op", Code: 7}}}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid descriptor: %v", err)
	}
	bad := map[string]*Descriptor{
		"nil":          nil,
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
	pins := map[BuiltinType]int64{
		BuiltinObject: 0, BuiltinBool: 2, BuiltinInt: 3, BuiltinFloat: 4,
		BuiltinString: 5, BuiltinInt64: 108, BuiltinColor: 87,
		BuiltinTypeType: 1027, BuiltinBigFloat: 69, BuiltinVector3: 6,
		BuiltinVector2: 159, BuiltinProperty: 180, BuiltinEventID: 358,
		BuiltinScriptID: 286, BuiltinStaticScriptID: 287, BuiltinComponent: 164,
		BuiltinList: 19, BuiltinMap: 217,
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

func TestVectorAxesPerBuiltin(t *testing.T) {
	// V1 bind/vector_expr.go VectorExpressions: Vector2 has X/Y axes,
	// Vector3 has X/Y/Z, Quaternion has no axis ABI.
	if !BuiltinVector2.HasVectorAxis(VectorAxisX) || !BuiltinVector2.HasVectorAxis(VectorAxisY) {
		t.Fatal("Vector2 must have X/Y axes")
	}
	if BuiltinVector2.HasVectorAxis(VectorAxisZ) {
		t.Fatal("Vector2 must not have a Z axis")
	}
	if !BuiltinVector3.HasVectorAxis(VectorAxisZ) {
		t.Fatal("Vector3 must have a Z axis")
	}
	if BuiltinQuaternion.HasVectorAxis(VectorAxisX) {
		t.Fatal("Quaternion has no axis ABI (V1 vector_expr.go)")
	}
	if BuiltinInt.HasVectorAxis(VectorAxisX) {
		t.Fatal("non-vector builtin must not report axes")
	}
	ax, ok := ParseVectorAxis("Y")
	if !ok || ax != VectorAxisY || ax.String() != "Y" {
		t.Fatalf("ParseVectorAxis(Y)=%v,%v", ax, ok)
	}
	if _, ok := ParseVectorAxis("W"); ok {
		t.Fatal("W is not a vector axis name in the grammar")
	}
	if _, ok := ParseVectorAxis(""); ok {
		t.Fatal("empty axis name must not parse")
	}
}

func TestCarrierSpecTable(t *testing.T) {
	// CarrierSpec is the single data row consumers ask about builtin
	// carriers (name/pin/scalar/numeric/vector) instead of switching
	// on the enum at each site.
	c := CarrierOf(BuiltinInt64)
	if c.Name != "int64" || c.Scalar != ScalarInt || !c.HasPin || c.Pin != 108 || !c.Numeric || c.VectorCarrier {
		t.Fatalf("int64 spec=%+v", c)
	}
	if !CarrierOf(BuiltinBigFloat).Numeric || CarrierOf(BuiltinString).Numeric {
		t.Fatal("numeric flags wrong")
	}
	if !CarrierOf(BuiltinVector2).VectorCarrier || !CarrierOf(BuiltinQuaternion).VectorCarrier {
		t.Fatal("vector carrier flags wrong")
	}
	if CarrierOf(BuiltinUnknown).Name != "" || CarrierOf(BuiltinUnknown).Numeric {
		t.Fatal("unknown carrier must be zero row")
	}
	all := AllCarriers()
	if len(all) != len(AllBuiltins()) {
		t.Fatalf("AllCarriers=%d want %d", len(all), len(AllBuiltins()))
	}
	for _, tc := range all {
		if tc.Name != tc.Type.Name() {
			t.Fatalf("carrier %v name %q != table %q", tc.Type, tc.Name, tc.Type.Name())
		}
	}
}

func TestCarrierBoxedAndABITables(t *testing.T) {
	if !CarrierOf(BuiltinInt64).Boxed || CarrierOf(BuiltinInt).Boxed {
		t.Fatal("only int64 carrier is boxed")
	}
	v2, ok := VectorABIOf(BuiltinVector2)
	if !ok || v2.Constructor != "NewVector2" || v2.Read[VectorAxisX] != "Vector2GetX" || v2.Write[VectorAxisY] != "Vector2SetY" {
		t.Fatalf("Vector2 ABI=%+v,%v", v2, ok)
	}
	if _, bad := v2.Read[VectorAxisZ]; bad {
		t.Fatal("Vector2 must have no Z read ABI")
	}
	v3, ok := VectorABIOf(BuiltinVector3)
	if !ok || v3.Binary["*"] != "Mul" || v3.Read[VectorAxisZ] != "GetZ" {
		t.Fatalf("Vector3 ABI=%+v,%v", v3, ok)
	}
	if _, ok := VectorABIOf(BuiltinQuaternion); ok {
		t.Fatal("Quaternion has no vector ABI (V1)")
	}
	ls, ok := CollectionSpecOf(BuiltinList)
	if !ok || ls.Lib != "List.fcc" || ls.Read != "ListGetElement" || ls.Write != "ListSetElement" {
		t.Fatalf("List spec=%+v,%v", ls, ok)
	}
	ms, ok := CollectionSpecOf(BuiltinMap)
	if !ok || ms.Lib != "Map.fcc" || ms.Read != "MapGetValue" || ms.Write != "SetElement" {
		t.Fatalf("Map spec=%+v,%v", ms, ok)
	}
	if _, ok := CollectionSpecOf(BuiltinInt); ok {
		t.Fatal("int is not a collection carrier")
	}
}

func TestOpcodeCallerNames(t *testing.T) {
	for _, spec := range OB56Opcodes() {
		if CallerName(spec.Name) == "" {
			t.Fatalf("opcode %s has no caller name", spec.Name)
		}
		if spec.Name == OpCodeBlock && CallerName(spec.Name) != "CodeBlock" {
			t.Fatalf("CodeBlock caller=%q", CallerName(spec.Name))
		}
	}
	if got := CallerName(OpGlobalEntity); got != "Invoke GetGlobalEntity" {
		t.Fatalf("global entity caller=%q", got)
	}
	if got := CallerName(OpSetGraphField); got != "Invoke SetGraphProperty" {
		t.Fatalf("set graph caller=%q", got)
	}
	if ThisEntityOwner != "Entity" || GlobalEntityOwner != "Global" {
		t.Fatalf("entity owner spellings changed: %q/%q", ThisEntityOwner, GlobalEntityOwner)
	}
	if ErasedListID != 1 || ErasedMapID != 216 {
		t.Fatalf("erased collection IDs changed: %d/%d", ErasedListID, ErasedMapID)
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
