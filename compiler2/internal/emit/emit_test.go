package emit_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/emit"
	"craftland/compiler2/internal/ir"
)

func testCodec(t *testing.T) *compwire.Codec {
	t.Helper()
	c, err := compwire.New(compwire.OB56WireSchemaID)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func litOp(kind ir.LitKind, text string) *ir.Operand {
	return &ir.Operand{Kind: ir.OpLit, Lit: kind, Text: text}
}

func sampleAssembly() *ir.AssemblyFile {
	return &ir.AssemblyFile{
		Path: "Types.fcc",
		Types: []ir.UgcTypeIR{
			{Name: "Mode", ID: 9001, Declare: 1, Bases: []uint64{3}},
			{Name: "Widget", ID: 9002, Declare: 2, Bases: []uint64{164}},
			{Name: "Number", ID: 9003, Declare: 4, Accept: []uint64{3, 5}},
			{Name: "Pair", ID: 9004, Declare: 64},
			{ID: 9100, Declare: 16, GenericsID: 1, T0: 3},
		},
		Props: []ir.PropIR{
			{Name: "Size", ID: 9201, TypeID: 3, Attributes: 4, Default: litOp(ir.LitInt, "3")},
			{Name: "Code", ID: 9202, TypeID: 7, Attributes: 36},
			{Name: "Items", ID: 9203, TypeID: 9100, Attributes: 4,
				Default: &ir.Operand{Kind: ir.OpComposite, Elems: []ir.Elem{
					{Value: litOp(ir.LitInt, "2")},
					{Value: litOp(ir.LitInt, "4")},
				}}},
			{Name: "Tags", ID: 9204, TypeID: 9101, Attributes: 4,
				Default: &ir.Operand{Kind: ir.OpComposite, Elems: []ir.Elem{
					{Key: litOp(ir.LitString, `"row"`), Value: litOp(ir.LitString, `"v"`)},
				}}},
		},
		Comps: []ir.CompIR{
			{ID: 9002, Props: []uint64{9201, 9202}},
			{ID: 9004, Props: []uint64{9203, 9204}},
		},
		Enums: []ir.EnumIR{
			{Name: "Mode", TypeID: 9001, ItemTypeID: 3, Items: []ir.EnumItemIR{
				{Name: "One", Value: litOp(ir.LitInt, "1")},
				{Name: "Two", Value: litOp(ir.LitInt, "2")},
			}},
		},
		Events: []ir.EventIR{
			{Name: "Ping", ID: 9301, ArgTypes: []uint64{3}, ArgNames: []string{"value"}},
		},
	}
}

func TestAssemblyEncodesHeaderDeclarations(t *testing.T) {
	c := testCodec(t)
	msg, present, err := emit.Assembly(sampleAssembly())
	if err != nil {
		t.Fatal(err)
	}
	if !present {
		t.Fatal("header assembly must be present")
	}
	if msg.Str(compwire.AssemblyFieldScriptPath) != "./Assets/Types.fcc" {
		t.Fatalf("script path = %q", msg.Str(compwire.AssemblyFieldScriptPath))
	}
	data, err := c.Encode(msg)
	if err != nil {
		t.Fatal(err)
	}
	got := c.Decode(data, "Assembly")
	tree := got.Msg(compwire.AssemblyFieldCustomTypeMap)
	if tree == nil {
		t.Fatal("missing TypeTree")
	}
	types := tree.Msgs(compwire.TypeTreeFieldTypeMap)
	if len(types) != 5 {
		t.Fatalf("types = %d, want 5", len(types))
	}
	byName := map[string]*compwire.Message{}
	for _, ut := range types {
		byName[ut.Str(compwire.UgcTypeFieldName)] = ut
	}
	widget := byName["Widget"]
	if widget == nil {
		t.Fatal("Widget type missing")
	}
	if d, _ := widget.Var(compwire.UgcTypeFieldDeclare); d != 2 {
		t.Fatalf("Widget declare = %d", d)
	}
	if bases := widget.Packed(compwire.UgcTypeFieldBaseTypeIDs); len(bases) != 1 || bases[0] != 164 {
		t.Fatalf("Widget bases = %v", bases)
	}
	alias := byName["Number"]
	if alias == nil {
		t.Fatal("Number alias missing")
	}
	if acc := alias.Packed(compwire.UgcTypeFieldAcceptIDs); len(acc) != 2 || acc[0] != 3 || acc[1] != 5 {
		t.Fatalf("alias accept = %v", acc)
	}
	props := tree.Msgs(compwire.TypeTreeFieldCmpProps)
	if len(props) != 4 {
		t.Fatalf("props = %d, want 4", len(props))
	}
	propByName := map[string]*compwire.Message{}
	for _, p := range props {
		propByName[p.Str(compwire.TypePropFieldName)] = p
	}
	size := propByName["Size"]
	if size == nil {
		t.Fatal("Size prop missing")
	}
	if dv := size.Msg(compwire.TypePropFieldDefaultValue); dv == nil {
		t.Fatal("Size default missing")
	} else if v, _ := dv.Var(compwire.VarValueFieldIntValue); v != 3 {
		t.Fatalf("Size default = %d", v)
	}
	if attrs, _ := propByName["Code"].Var(compwire.TypePropFieldAttributes); attrs != 36 {
		t.Fatalf("Code attrs = %d", attrs)
	}
	// List default: IsList + ListValue entries.
	items := propByName["Items"].Msg(compwire.TypePropFieldDefaultValue)
	if items == nil {
		t.Fatal("Items default missing")
	}
	if v, _ := items.Var(compwire.VarValueFieldIsList); v != 1 {
		t.Fatalf("Items IsList = %d", v)
	}
	listVals := items.Msgs(compwire.VarValueFieldListValue)
	if len(listVals) != 2 {
		t.Fatalf("Items list len = %d", len(listVals))
	}
	if v, _ := listVals[1].Var(compwire.VarValueFieldIntValue); v != 4 {
		t.Fatalf("Items[1] = %d", v)
	}
	// Map default: IsMap + MapValue keys/values.
	tags := propByName["Tags"].Msg(compwire.TypePropFieldDefaultValue)
	if tags == nil {
		t.Fatal("Tags default missing")
	}
	if v, _ := tags.Var(compwire.VarValueFieldIsMap); v != 1 {
		t.Fatalf("Tags IsMap = %d", v)
	}
	mv := tags.Msg(compwire.VarValueFieldMapValue)
	if mv == nil || mv.Str(compwire.MapValueFieldKeys) == "" && len(mv.Msgs(compwire.MapValueFieldKeys)) == 0 {
		t.Fatal("Tags MapValue missing")
	}
	if s := mv.Msgs(compwire.MapValueFieldKeys)[0].Str(compwire.VarValueFieldStringValue); s != "row" {
		t.Fatalf("Tags key = %q", s)
	}
	comps := tree.Msgs(compwire.TypeTreeFieldComponents)
	if len(comps) != 2 {
		t.Fatalf("comps = %d, want 2", len(comps))
	}
	enums := got.Msgs(compwire.AssemblyFieldCustomEnumData)
	if len(enums) != 1 {
		t.Fatalf("enums = %d, want 1", len(enums))
	}
	items2 := enums[0].Msgs(compwire.EnumTypeFieldItemData)
	if len(items2) != 2 {
		t.Fatalf("enum items = %d", len(items2))
	}
	if v, _ := items2[1].Msg(compwire.EnumItemFieldValue).Var(compwire.VarValueFieldIntValue); v != 2 {
		t.Fatalf("enum item Two value = %d", v)
	}
	events := got.Msgs(compwire.AssemblyFieldCustomEvent)
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	ev := events[0]
	if ev.Str(compwire.CustomEventFieldName) != "Ping" {
		t.Fatalf("event name = %q", ev.Str(compwire.CustomEventFieldName))
	}
	if args := ev.Packed(compwire.CustomEventFieldArgsType); len(args) != 1 || args[0] != 3 {
		t.Fatalf("event args = %v", args)
	}
	// ArgsName is a repeated string field; decode keeps order.
	nameField := ev.Str(compwire.CustomEventFieldArgsName)
	if nameField != "value" {
		t.Fatalf("event arg name = %q", nameField)
	}
}

func TestAssemblyPresenceRules(t *testing.T) {
	// Empty graph file: no assembly.
	_, present, err := emit.Assembly(&ir.AssemblyFile{Path: "Probe.fcg"})
	if err != nil {
		t.Fatal(err)
	}
	if present {
		t.Fatal("empty graph file must not produce an assembly")
	}
	// Empty header file: assembly with only the script path.
	m, present, err := emit.Assembly(&ir.AssemblyFile{Path: "Empty.fcc"})
	if err != nil {
		t.Fatal(err)
	}
	if !present {
		t.Fatal("empty header file must produce an assembly")
	}
	if m.Str(compwire.AssemblyFieldScriptPath) != "./Assets/Empty.fcc" {
		t.Fatalf("script path = %q", m.Str(compwire.AssemblyFieldScriptPath))
	}
	if m.Msg(compwire.AssemblyFieldCustomTypeMap) != nil {
		t.Fatal("empty header must have no TypeTree")
	}
	// Graph file with entries: present.
	_, present, err = emit.Assembly(&ir.AssemblyFile{
		Path:  "Probe.fcg",
		Types: []ir.UgcTypeIR{{Name: "Inline", ID: 1, Declare: 2, Bases: []uint64{164}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !present {
		t.Fatal("graph file with declarations must produce an assembly")
	}
}

func TestScalarValueEncodings(t *testing.T) {
	c := testCodec(t)
	asm := &ir.AssemblyFile{
		Path: "Vals.fcc",
		Props: []ir.PropIR{
			{Name: "Ratio", ID: 1, TypeID: 5, Attributes: 4, Default: litOp(ir.LitFloat, "0.25")},
			{Name: "Label", ID: 2, TypeID: 7, Attributes: 4, Default: litOp(ir.LitString, `"hi\n"`)},
			{Name: "Flag", ID: 3, TypeID: 4, Attributes: 4, Default: litOp(ir.LitBool, "true")},
			{Name: "Tint", ID: 4, TypeID: 87, Attributes: 4, Default: litOp(ir.LitColor, "#FF0000FF")},
			{Name: "Neg", ID: 5, TypeID: 3, Attributes: 4, Default: litOp(ir.LitInt, "-12")},
		},
	}
	msg, _, err := emit.Assembly(asm)
	if err != nil {
		t.Fatal(err)
	}
	data, err := c.Encode(msg)
	if err != nil {
		t.Fatal(err)
	}
	got := c.Decode(data, "Assembly")
	tree := got.Msg(compwire.AssemblyFieldCustomTypeMap)
	props := map[string]*compwire.Message{}
	for _, p := range tree.Msgs(compwire.TypeTreeFieldCmpProps) {
		props[p.Str(compwire.TypePropFieldName)] = p.Msg(compwire.TypePropFieldDefaultValue)
	}
	// float: field 6 fixed little-endian float32.
	fb := props["Ratio"].Bytes(compwire.VarValueFieldFloatValue)
	if len(fb) != 4 {
		t.Fatalf("float bytes = %x", fb)
	}
	bits := uint32(fb[0]) | uint32(fb[1])<<8 | uint32(fb[2])<<16 | uint32(fb[3])<<24
	if math.Float32frombits(bits) != 0.25 {
		t.Fatalf("float value bits = %08x", bits)
	}
	if s := props["Label"].Str(compwire.VarValueFieldStringValue); s != "hi\n" {
		t.Fatalf("string default = %q", s)
	}
	if v, _ := props["Flag"].Var(compwire.VarValueFieldBoolValue); v != 1 {
		t.Fatalf("bool default = %d", v)
	}
	// Color #FF0000FF packs to signed int32 0xFF0000FF.
	neg12 := int64(-12)
	tintBits := uint32(0xFF0000FF)
	tintVal := int64(int32(tintBits))
	if v, _ := props["Tint"].Var(compwire.VarValueFieldIntValue); v != uint64(tintVal) {
		t.Fatalf("color default = %d", v)
	}
	if v, _ := props["Neg"].Var(compwire.VarValueFieldIntValue); v != uint64(neg12) {
		t.Fatalf("neg default = %d", v)
	}
}

func TestAssemblyRejectsNonConstantDefault(t *testing.T) {
	asm := &ir.AssemblyFile{
		Path: "Bad.fcc",
		Props: []ir.PropIR{
			{Name: "X", ID: 1, TypeID: 3, Attributes: 4,
				Default: &ir.Operand{Kind: ir.OpName, Name: "something"}},
		},
	}
	if _, _, err := emit.Assembly(asm); err == nil {
		t.Fatal("non-constant default must fail closed")
	}
}

func TestManifestSkeleton(t *testing.T) {
	data, err := emit.Manifest(map[string]string{
		"blob-a": "./Assets/Probe.fcg",
		"blob-b": "./Assets/Other.fcg",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Fatal("manifest must end with newline")
	}
	var doc struct {
		ScriptDepend        map[string]json.RawMessage `json:"ScriptDepend"`
		ModuleDepend        []string                   `json:"ModuleDepend"`
		ForceExportScripts  map[string][]string        `json:"ForceExportScripts"`
		GraphID2Path        map[string]string          `json:"GraphID2Path"`
		ElementEnumValueIDs map[string]json.RawMessage `json:"ElementEnumValueIDs"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.GraphID2Path["blob-a"] != "./Assets/Probe.fcg" || len(doc.GraphID2Path) != 2 {
		t.Fatalf("GraphID2Path = %v", doc.GraphID2Path)
	}
	if doc.ScriptDepend == nil || doc.ForceExportScripts == nil || doc.ElementEnumValueIDs == nil {
		t.Fatal("skeleton maps must be objects, not null")
	}
	if doc.ModuleDepend == nil {
		t.Fatal("ModuleDepend must be [], not null")
	}
	if !strings.Contains(string(data), `"ScriptDepend": {}`) {
		t.Fatalf("empty ScriptDepend must render as {}:\n%s", data)
	}
}

func BenchmarkAssemblyEncode(b *testing.B) {
	c, err := compwire.New(compwire.OB56WireSchemaID)
	if err != nil {
		b.Fatal(err)
	}
	msg, _, err := emit.Assembly(sampleAssembly())
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := c.Encode(msg); err != nil {
			b.Fatal(err)
		}
	}
}

func TestDisplayPath(t *testing.T) {
	cases := map[string]string{
		"Types.fcc":        "./Assets/Types.fcc",
		"Assets/Types.fcc": "./Assets/Types.fcc",
		"sub/X.fcc":        "./Assets/sub/X.fcc",
	}
	for in, want := range cases {
		if got := emit.DisplayPath(in); got != want {
			t.Errorf("DisplayPath(%q) = %q, want %q", in, got, want)
		}
	}
}
