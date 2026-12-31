package emit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/lower"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

func parseFixtureFiles(t *testing.T, paths ...string) []*ast.File {
	t.Helper()
	var files []*ast.File
	for i, p := range paths {
		data, err := os.ReadFile(filepath.Join(benchFixtureRoot, filepath.FromSlash(p)))
		if err != nil {
			t.Fatal(err)
		}
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(i + 1), Path: p, Bytes: data}, bag)
		if f != nil && strings.HasPrefix(p, "builtin/") {
			f.Path = filepath.Base(p)
		}
		if f == nil || bag.HasErrors() {
			t.Fatalf("fixture %s parse: %d diags", p, len(bag.Items()))
		}
		files = append(files, f)
	}
	return files
}

type asmPipeline struct {
	reg   *sema.Registry
	al    *alloc.Allocator
	files []*ir.File
}

func runAsmPipeline(t *testing.T, mirror *toolchain.Mirror) asmPipeline {
	t.Helper()
	project := parseFixtureFiles(t,
		"project/Assets/Types.fcc",
		"project/Assets/Other.fcg",
		"project/Assets/Main.fcg",
	)
	builtin := parseFixtureFiles(t, "builtin/Lib.fcc")
	reg := sema.Build(project, builtin, nil, nil)
	if mirror == nil {
		mirror = asmMirror()
	}
	reg.AttachMirror(mirror)
	res := sema.CheckProgram(reg, project, sema.PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("checker diags: %v", res.Diags.Items())
	}
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)
	reg.InternDerivedTypes(&res)
	al.FreezeTypes()
	irFiles, bag := lower.LowerProject(project, &res, reg, al, 0)
	if bag.HasErrors() {
		t.Fatalf("lower diags: %v", bag.Items())
	}
	return asmPipeline{reg: reg, al: al, files: irFiles}
}

func asmMirror() *toolchain.Mirror {
	m := stmtMirror()
	m.TypesByName["Counter"] = 6101
	m.ComponentsByFile["Lib.fcc"]["Counter"] = toolchain.MirrorComponent{Name: "Counter", ID: 6101}
	return m
}

func emitAssemblies(t *testing.T, p asmPipeline) ([]emit.EmittedAssembly, *contract.Bag) {
	t.Helper()
	ed := &toolchain.EditorSnapshot{Contract: toolchain.DefaultEditorContract()}
	p.reg.AttachMirror(asmMirror())
	p.reg.AttachAllocator(p.al)
	deps := emit.Deps{
		IntrinsicAPIs: emit.BuildIntrinsicAPIs(p.reg.APIID), HasEditor: true, TupleAssembly: ed.Contract.TupleAssembly,
		GraphID: assembly.GraphIDFunc(ed), DisplayPath: assembly.DisplayPathFunc(),
	}
	return emit.EmitAssemblies(p.files, deps, 0)
}

func findUgc(t *testing.T, tree *wire.Msg, name string) *wire.Msg {
	t.Helper()
	for _, m := range tree.GetMessages(wire.TypeTree_TypeMap) {
		if m.GetString(wire.UgcType_Name) == name {
			return m
		}
	}
	t.Fatalf("UgcType %q not found", name)
	return nil
}

func findProp(t *testing.T, tree *wire.Msg, name string) *wire.Msg {
	t.Helper()
	for _, m := range tree.GetMessages(wire.TypeTree_CmpProps) {
		if m.GetString(wire.TypeProp_Name) == name {
			return m
		}
	}
	t.Fatalf("TypeProp %q not found", name)
	return nil
}

func packedOf(m *wire.Msg, f wire.Field) []uint64 {
	return m.GetPacked(f)
}

// TestEmitAssemblyDeclKinds pins per-decl-kind assembly shapes
// on the checker fixture through the full pipeline.
func TestEmitAssemblyDeclKinds(t *testing.T) {
	p := runAsmPipeline(t, nil)
	out, bag := emitAssemblies(t, p)
	if bag.HasErrors() {
		t.Fatalf("assembly diags: %v", bag.Items())
	}
	var asm *wire.Msg
	for _, a := range out {
		if strings.HasSuffix(a.Path, "Types.fcc") {
			asm = a.Msg
		}
	}
	if asm == nil {
		t.Fatalf("no Types.fcc assembly in %d outputs", len(out))
	}
	if got := asm.GetString(wire.Assembly_OriginalScriptPath); !strings.HasSuffix(got, "Types.fcc") {
		t.Errorf("OriginalScriptPath = %q", got)
	}
	tree := asm.GetMessage(wire.Assembly_CustomTypeMap)
	if tree == nil {
		t.Fatal("no TypeTree")
	}
	// Enum: string carrier, explicit items.
	mood := findUgc(t, tree, "Mood")
	if d, _ := mood.GetVar(wire.UgcType_Declare); d != 1 {
		t.Errorf("Mood declare = %d, want 1", d)
	}
	if bases := packedOf(mood, wire.UgcType_BaseTypeIDs); len(bases) != 1 || bases[0] != 5 {
		t.Errorf("Mood bases = %v, want [string pin 5]", bases)
	}
	// Rank: sequential int items 5,6,-1,0.
	if d, _ := findUgc(t, tree, "Rank").GetVar(wire.UgcType_Declare); d != 1 {
		t.Errorf("Rank declare = %d", d)
	}
	enums := map[string]*wire.Msg{}
	for _, e := range asm.GetMessages(wire.Assembly_CustomEnumData) {
		enums[e.GetString(wire.EnumType_Name)] = e
	}
	rank, ok := enums["Rank"]
	if !ok {
		t.Fatal("Rank enum data missing")
	}
	if it, _ := rank.GetVar(wire.EnumType_ItemTypeID); it != 3 {
		t.Errorf("Rank itemType = %d, want int pin 3", it)
	}
	items := rank.GetMessages(wire.EnumType_ItemData)
	wantVals := []int64{5, 6, -1, 0}
	if len(items) != len(wantVals) {
		t.Fatalf("Rank items = %d", len(items))
	}
	for i, want := range wantVals {
		vm := items[i].GetMessage(wire.EnumItem_Value)
		got, ok := vm.GetVar(wire.VarValue_IntValue)
		if !ok || int64(got) != want {
			t.Errorf("Rank item %d = %d,%v want %d (sequential)", i, got, ok, want)
		}
	}
	moodEnum := enums["Mood"]
	mitems := moodEnum.GetMessages(wire.EnumType_ItemData)
	if len(mitems) != 2 || mitems[0].GetMessage(wire.EnumItem_Value).GetString(wire.VarValue_StringValue) != "calm" {
		t.Errorf("Mood items = %+v", mitems)
	}
	// Tuple: declare 64, props with defaults, TypeComp packed.
	pair := findUgc(t, tree, "Pair")
	if d, _ := pair.GetVar(wire.UgcType_Declare); d != 64 {
		t.Errorf("Pair declare = %d, want tuple 64", d)
	}
	low := findProp(t, tree, "Low")
	if at, _ := low.GetVar(wire.TypeProp_Attributes); at != 4 {
		t.Errorf("Low attrs = %d, want 4", at)
	}
	if dv := low.GetMessage(wire.TypeProp_DefaultValue); dv == nil {
		t.Error("Low default missing")
	} else if iv, _ := dv.GetVar(wire.VarValue_IntValue); iv != 0 {
		t.Errorf("Low default = %d, want 0", iv)
	}
	// Component: declare 2, bases [164, Counter], readonly attr.
	view := findUgc(t, tree, "View")
	if d, _ := view.GetVar(wire.UgcType_Declare); d != 2 {
		t.Errorf("View declare = %d, want 2", d)
	}
	bases := packedOf(view, wire.UgcType_BaseTypeIDs)
	if len(bases) != 2 || bases[0] != 164 || bases[1] != 6101 {
		t.Errorf("View bases = %v, want [164 Counter]", bases)
	}
	serial := findProp(t, tree, "Serial")
	if at, _ := serial.GetVar(wire.TypeProp_Attributes); at != 36 {
		t.Errorf("Serial attrs = %d, want 4|32=36", at)
	}
	if dv := serial.GetMessage(wire.TypeProp_DefaultValue); dv == nil {
		t.Error("Serial default missing")
	} else if iv, _ := dv.GetVar(wire.VarValue_IntValue); iv != 3 {
		t.Errorf("Serial default = %d, want 3", iv)
	}
	title := findProp(t, tree, "Title")
	if at, _ := title.GetVar(wire.TypeProp_Attributes); at != 4 {
		t.Errorf("Title attrs = %d, want 4", at)
	}
	// Define: declare 1 base int pin.
	score := findUgc(t, tree, "Score")
	if d, _ := score.GetVar(wire.UgcType_Declare); d != 1 {
		t.Errorf("Score declare = %d", d)
	}
	if bases := packedOf(score, wire.UgcType_BaseTypeIDs); len(bases) != 1 || bases[0] != 3 {
		t.Errorf("Score bases = %v, want [int pin 3]", bases)
	}
	// Aliases declare 4 AcceptTypeIDs.
	st := findUgc(t, tree, "ScoreText")
	if d, _ := st.GetVar(wire.UgcType_Declare); d != 4 {
		t.Errorf("ScoreText declare = %d, want 4", d)
	}
	if refs := packedOf(st, wire.UgcType_AcceptTypeIDs); len(refs) != 1 || refs[0] != 5 {
		t.Errorf("ScoreText refs = %v, want [string pin 5]", refs)
	}
	// FuncPoint and declare-graph carry no assembly entries.
	for _, m := range tree.GetMessages(wire.TypeTree_TypeMap) {
		if n := m.GetString(wire.UgcType_Name); n == "ScoreFunc" || n == "Api" {
			t.Errorf("unexpected assembly entry for %q", n)
		}
	}
	// Event: args typed + named.
	events := asm.GetMessages(wire.Assembly_CustomEventData)
	if len(events) != 1 {
		t.Fatalf("events = %d, want Tick only", len(events))
	}
	ev := events[0]
	if ev.GetString(wire.CustomEvent_Name) != "Tick" {
		t.Errorf("event name = %q", ev.GetString(wire.CustomEvent_Name))
	}
	if ats := ev.GetPacked(wire.CustomEvent_ArgsType); len(ats) != 1 || ats[0] != 3 {
		t.Errorf("Tick ArgsType = %v, want [int pin 3]", ats)
	}
	names := ev.Values(wire.CustomEvent_ArgsName)
	if len(names) != 1 {
		t.Errorf("Tick ArgsName = %v", names)
	}
}

// TestEmitAssemblyGenerics pins derived generic registration
// (List<int> interned entry) and the all-object collapse
// entries (family IDs with no parts).
func TestEmitAssemblyGenerics(t *testing.T) {
	p := runAsmPipeline(t, nil)
	out, bag := emitAssemblies(t, p)
	if bag.HasErrors() {
		t.Fatalf("assembly diags: %v", bag.Items())
	}
	var asm *wire.Msg
	for _, a := range out {
		if strings.HasSuffix(a.Path, "Types.fcc") {
			asm = a.Msg
		}
	}
	tree := asm.GetMessage(wire.Assembly_CustomTypeMap)
	// View.Scores prop type is the interned List<int> ID.
	scores := findProp(t, tree, "Scores")
	scoresType, _ := scores.GetVar(wire.TypeProp_Type)
	if scoresType == 0 || scoresType == 1 {
		t.Fatalf("Scores type = %d, want interned List<int> ID", scoresType)
	}
	// Bag prop type collapsed to family 1.
	bagProp := findProp(t, tree, "Bag")
	if bt, _ := bagProp.GetVar(wire.TypeProp_Type); bt != dialect.AssemblyFamilyList {
		t.Errorf("Bag type = %d, want family %d", bt, dialect.AssemblyFamilyList)
	}
	// Generic declarations present for both IDs.
	var listEntry, erasedEntry *wire.Msg
	for _, m := range tree.GetMessages(wire.TypeTree_TypeMap) {
		if d, _ := m.GetVar(wire.UgcType_Declare); d != 16 {
			continue
		}
		if id, _ := m.GetVar(wire.UgcType_ID); id == scoresType {
			listEntry = m
		}
		if id, _ := m.GetVar(wire.UgcType_ID); id == dialect.AssemblyFamilyList {
			erasedEntry = m
		}
	}
	if listEntry == nil {
		t.Fatal("List<int> generic declaration missing")
	}
	if gid, _ := listEntry.GetVar(wire.UgcType_GenericsID); gid != dialect.AssemblyFamilyList {
		t.Errorf("List<int> GenericsID = %d, want family 1", gid)
	}
	if t0, _ := listEntry.GetVar(wire.UgcType_T0ID); t0 != 3 {
		t.Errorf("List<int> T0ID = %d, want int pin 3", t0)
	}
	if erasedEntry == nil {
		t.Fatal("erased List<object> generic declaration missing")
	}
	if _, ok := erasedEntry.GetVar(wire.UgcType_T0ID); ok {
		t.Error("erased entry must carry no T0ID")
	}
	// Stock order: generic declarations interleave right
	// after the declaration that first references them
	// (View's List<int> then erased List<object>, in field
	// encounter order) — not appended sorted at the end.
	entries := tree.GetMessages(wire.TypeTree_TypeMap)
	viewIdx, listIdx, erasedIdx := -1, -1, -1
	for i, m := range entries {
		if m.GetString(wire.UgcType_Name) == "View" {
			viewIdx = i
		}
		if id, _ := m.GetVar(wire.UgcType_ID); id == scoresType {
			listIdx = i
		}
		if id, _ := m.GetVar(wire.UgcType_ID); id == dialect.AssemblyFamilyList {
			erasedIdx = i
		}
	}
	if viewIdx < 0 || listIdx != viewIdx+1 || erasedIdx != viewIdx+2 {
		t.Errorf("generic interleave: view=%d list=%d erased=%d, want consecutive view,list,erased", viewIdx, listIdx, erasedIdx)
	}
}

// TestEmitAssemblyPresence pins the header-file presence rule:
// empty header files still emit an assembly (path only),
// graph files emit none.
func TestEmitAssemblyPresence(t *testing.T) {
	empty := &ir.File{Path: "Assets/Empty.fcc", Kind: ir.HeaderFileKind}
	graph := &ir.File{
		Path: "Assets/G.fcg", Kind: ir.GraphFileKind,
		Graph: &ir.Graph{Name: "G", Module: "Assets/G.fcg"},
	}
	out, bag := emit.EmitAssemblies([]*ir.File{empty, graph}, emit.Deps{
		GraphID: assembly.GraphIDFunc(nil), DisplayPath: assembly.DisplayPathFunc(),
	}, 0)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	if len(out) != 1 || out[0].Path != "Assets/Empty.fcc" {
		t.Fatalf("assemblies = %+v, want only Empty.fcc", out)
	}
	if got := out[0].Msg.GetString(wire.Assembly_OriginalScriptPath); got != "./Assets/Empty.fcc" {
		t.Errorf("path field = %q", got)
	}
	if out[0].Msg.GetMessage(wire.Assembly_CustomTypeMap) != nil {
		t.Error("empty header must carry no TypeTree")
	}
	// Without the tuple-assembly contract, tuple decls are
	// skipped entirely but the file still emits.
	p := runAsmPipeline(t, nil)
	edOff := &toolchain.EditorSnapshot{} // Contract zero: TupleAssembly false
	p.reg.AttachMirror(asmMirror())
	p.reg.AttachAllocator(p.al)
	out2, _ := emit.EmitAssemblies(p.files, emit.Deps{IntrinsicAPIs: emit.BuildIntrinsicAPIs(p.reg.APIID), GraphID: assembly.GraphIDFunc(edOff), DisplayPath: assembly.DisplayPathFunc()}, 0)
	var asm2 *wire.Msg
	for _, a := range out2 {
		if strings.HasSuffix(a.Path, "Types.fcc") {
			asm2 = a.Msg
		}
	}
	if asm2 == nil {
		t.Fatal("Types.fcc assembly missing with contract off")
	}
	tree2 := asm2.GetMessage(wire.Assembly_CustomTypeMap)
	for _, m := range tree2.GetMessages(wire.TypeTree_TypeMap) {
		if d, _ := m.GetVar(wire.UgcType_Declare); d == 64 {
			t.Error("tuple declared despite TupleAssembly off")
		}
	}
}

// TestEmitAssemblyEnumCarrierPins pins stock enum assembly
// item types for bool/float/vector-carried enums (probe
// 2026-12-30: Toggle ItemTypeID=bool pin 2, Weight=float 4,
// Offset=Vector2 159) driven by the lower-stamped
// ElemCarrier, with items encoded in the carrier shape.
func TestEmitAssemblyEnumCarrierPins(t *testing.T) {
	sym := func(name string) sema.SymbolID {
		return sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Types.fcc"}, Kind: sema.KindEnum, Name: name}
	}
	header := func(name string, id dialect.ID, carrier dialect.BuiltinType, members []ir.EnumMemberIR) ir.HeaderDecl {
		return ir.HeaderDecl{
			Kind: ir.HeaderEnum, Name: name, SymbolID: id, HasSymbol: true,
			Symbol: sym(name), Module: "Assets/Types.fcc",
			Payload: &ir.EnumHeaderPayload{Members: members, ElemCarrier: carrier},
		}
	}
	boolT := scalar(dialect.BuiltinBool)
	floatT := scalar(dialect.BuiltinFloat)
	vec2T := scalar(dialect.BuiltinVector2)
	file := &ir.File{
		Path: "Assets/Types.fcc", Kind: ir.HeaderFileKind,
		Headers: []ir.HeaderDecl{
			header("Toggle", 9001, dialect.BuiltinBool, []ir.EnumMemberIR{
				{Name: "Off", Value: litExpr(dialect.LitBool, "false", boolT, sp(2, 3))},
				{Name: "On", Value: litExpr(dialect.LitBool, "true", boolT, sp(3, 3))},
			}),
			header("Weight", 9002, dialect.BuiltinFloat, []ir.EnumMemberIR{
				{Name: "Full", Value: litExpr(dialect.LitFloat, "1.0", floatT, sp(5, 3))},
			}),
			header("Offset", 9003, dialect.BuiltinVector2, []ir.EnumMemberIR{
				{Name: "Ahead", Value: &ir.Expr{
					Kind: ir.ExprVectorLit, Span: sp(7, 3), Type: vec2T, HasType: true,
					Payload: &ir.VectorPayload{Head: "Vector2", Carrier: dialect.BuiltinVector2,
						Elems: []*ir.Expr{
							litExpr(dialect.LitFloat, "1.0", floatT, sp(7, 12)),
							litExpr(dialect.LitFloat, "2.0", floatT, sp(7, 17)),
						}},
				}},
			}),
		},
	}
	out, bag := emit.EmitAssemblies([]*ir.File{file}, emit.Deps{
		GraphID: assembly.GraphIDFunc(nil), DisplayPath: assembly.DisplayPathFunc(),
	}, 0)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	if len(out) != 1 {
		t.Fatalf("assemblies = %d, want 1", len(out))
	}
	enums := map[string]*wire.Msg{}
	for _, e := range out[0].Msg.GetMessages(wire.Assembly_CustomEnumData) {
		enums[e.GetString(wire.EnumType_Name)] = e
	}
	for name, want := range map[string]uint64{"Toggle": 2, "Weight": 4, "Offset": 159} {
		em, ok := enums[name]
		if !ok {
			t.Fatalf("enum %s assembly missing", name)
		}
		if it, _ := em.GetVar(wire.EnumType_ItemTypeID); it != want {
			t.Errorf("%s ItemTypeID = %d, want stock pin %d", name, it, want)
		}
	}
	if items := enums["Toggle"].GetMessages(wire.EnumType_ItemData); len(items) != 2 {
		t.Fatalf("Toggle items = %d", len(items))
	} else if bv, ok := items[1].GetMessage(wire.EnumItem_Value).GetVar(wire.VarValue_BoolValue); !ok || bv != 1 {
		t.Errorf("Toggle.On item = %d,%v want BoolValue 1", bv, ok)
	}
	if items := enums["Offset"].GetMessages(wire.EnumType_ItemData); len(items) != 1 {
		t.Fatalf("Offset items = %d", len(items))
	} else if got := items[0].GetMessage(wire.EnumItem_Value).GetBytes(wire.VarValue_Vector2Value); len(got) == 0 {
		t.Errorf("Offset.Ahead item carries no Vector2Value")
	}
}

func genRefForTest(fam ir.GenericFamily, id dialect.ID, args ...ir.TypeRef) ir.TypeRef {
	return ir.TypeRef{
		Class:   ir.TypeGeneric,
		Payload: &ir.GenericPayload{Family: fam, Args: args},
		IDs:     ir.TypeIDs{Storage: id, HasStorage: true, Declared: id, HasDeclared: true, Return: id, HasReturn: true},
	}
}

func typeMapSeqForTest(tree *wire.Msg) [][2]uint64 {
	var out [][2]uint64
	for _, m := range tree.GetMessages(wire.TypeTree_TypeMap) {
		d, _ := m.GetVar(wire.UgcType_Declare)
		id, _ := m.GetVar(wire.UgcType_ID)
		out = append(out, [2]uint64{d, id})
	}
	return out
}

// TestEmitAssemblyGenericPostOrder pins stock nested-generic
// emission order (probe 2026-12-30): inner generic
// declarations land before the outer shape referencing them,
// per field in encounter order.
func TestEmitAssemblyGenericPostOrder(t *testing.T) {
	strT := scalar(dialect.BuiltinString)
	intT := scalar(dialect.BuiltinInt)
	innerMap := genRefForTest(ir.FamilyMap, 8001, strT, intT)
	outerMap := genRefForTest(ir.FamilyMap, 8002, strT, innerMap)
	listInt := genRefForTest(ir.FamilyList, 8003, intT)
	outer2 := genRefForTest(ir.FamilyMap, 8004, strT, listInt)
	tupleSym := sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Types.fcc"}, Kind: sema.KindTuple, Name: "T"}
	fld := func(name string, typRef ir.TypeRef, pid dialect.ID) ir.Field {
		typ := typRef
		return ir.Field{Name: name, NameSpan: sp(2, 3), Type: &typ, Span: sp(2, 3), PropID: pid, HasPropID: true}
	}
	file := &ir.File{
		Path: "Assets/Types.fcc", Kind: ir.HeaderFileKind,
		Headers: []ir.HeaderDecl{{
			Kind: ir.HeaderTuple, Name: "T", SymbolID: 7001, HasSymbol: true,
			Symbol: tupleSym, Module: "Assets/Types.fcc",
			Payload: &ir.TupleHeaderPayload{Fields: []ir.Field{
				fld("A", outerMap, 7101),
				fld("B", outer2, 7102),
			}},
		}},
	}
	out, bag := emit.EmitAssemblies([]*ir.File{file}, emit.Deps{
		HasEditor: true, TupleAssembly: true,
		GraphID: assembly.GraphIDFunc(nil), DisplayPath: assembly.DisplayPathFunc(),
	}, 0)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	tree := out[0].Msg.GetMessage(wire.Assembly_CustomTypeMap)
	got := typeMapSeqForTest(tree)
	want := [][2]uint64{{64, 7001}, {16, 8001}, {16, 8002}, {16, 8003}, {16, 8004}}
	if len(got) != len(want) {
		t.Fatalf("TypeMap seq = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("TypeMap[%d] = %v, want %v (all %v)", i, got[i], want[i], got)
		}
	}
}

// TestEmitAssemblyGenericComponentFirstGrouping pins stock
// grouping under component-last header order (probe
// 2026-12-30): a generic first referenced by a component
// (source-first) but also by an earlier-emitted tuple is
// declared with the tuple, before the component entry.
func TestEmitAssemblyGenericComponentFirstGrouping(t *testing.T) {
	strT := scalar(dialect.BuiltinString)
	intT := scalar(dialect.BuiltinInt)
	boolT := scalar(dialect.BuiltinBool)
	mapSI := genRefForTest(ir.FamilyMap, 8001, strT, intT)
	listB := genRefForTest(ir.FamilyList, 8002, boolT)
	compSym := sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Types.fcc"}, Kind: sema.KindComponent, Name: "C"}
	tupleSym := sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Types.fcc"}, Kind: sema.KindTuple, Name: "T"}
	fld := func(name string, typRef ir.TypeRef, pid dialect.ID) ir.Field {
		typ := typRef
		return ir.Field{Name: name, NameSpan: sp(2, 3), Type: &typ, Span: sp(2, 3), PropID: pid, HasPropID: true}
	}
	file := &ir.File{
		Path: "Assets/Types.fcc", Kind: ir.HeaderFileKind,
		Headers: []ir.HeaderDecl{
			{
				Kind: ir.HeaderComponent, Name: "C", SymbolID: 7001, HasSymbol: true,
				Symbol: compSym, Module: "Assets/Types.fcc",
				Payload: &ir.ComponentHeaderPayload{Fields: []ir.Field{fld("M", mapSI, 7101)}},
			},
			{
				Kind: ir.HeaderTuple, Name: "T", SymbolID: 7002, HasSymbol: true,
				Symbol: tupleSym, Module: "Assets/Types.fcc",
				Payload: &ir.TupleHeaderPayload{Fields: []ir.Field{fld("N", mapSI, 7102), fld("O", listB, 7103)}},
			},
		},
	}
	out, bag := emit.EmitAssemblies([]*ir.File{file}, emit.Deps{
		HasEditor: true, TupleAssembly: true,
		GraphID: assembly.GraphIDFunc(nil), DisplayPath: assembly.DisplayPathFunc(),
	}, 0)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	tree := out[0].Msg.GetMessage(wire.Assembly_CustomTypeMap)
	got := typeMapSeqForTest(tree)
	want := [][2]uint64{{64, 7002}, {16, 8001}, {16, 8002}, {2, 7001}}
	if len(got) != len(want) {
		t.Fatalf("TypeMap seq = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("TypeMap[%d] = %v, want %v (all %v)", i, got[i], want[i], got)
		}
	}
}

// TestEmitAssemblyAliasLeafProjections pins stock alias-leaf
// IDs (probe 2026-12-30): leaves resolve by DECLARED identity
// (editor enum wire ID, project enum/tuple allocated ID,
// interned derived generic ID), never the storage projection
// (element pin / erased family), and a generic leaf carries
// its declare-16 entry immediately before the alias entry.
func TestEmitAssemblyAliasLeafProjections(t *testing.T) {
	strT := scalar(dialect.BuiltinString)
	intT := scalar(dialect.BuiltinInt)
	named := func(origin sema.Origin, kind sema.Kind, name string, storage, declared dialect.ID) ir.TypeRef {
		return ir.TypeRef{
			Class:   ir.TypeNamed,
			Payload: &ir.NamedTypePayload{Symbol: sema.SymbolID{Module: sema.Module{Origin: origin, Path: "Assets/Types.fcc"}, Kind: kind, Name: name}, Name: name},
			IDs:     ir.TypeIDs{Storage: storage, HasStorage: true, Declared: declared, HasDeclared: true},
		}
	}
	editorEnum := named(sema.OriginEditor, sema.KindEnum, "EResKeySprite", 5, 503442)
	projEnum := named(sema.OriginProject, sema.KindEnum, "ProjEnum", 3, 7001)
	listInt := genRefForTest(ir.FamilyList, 8001, intT)
	// Erased storage (family 1) must not win over declared.
	listInt.IDs.Storage = dialect.ID(dialect.AssemblyFamilyList)
	pair := named(sema.OriginProject, sema.KindTuple, "Pair", 1, 7002)
	alias := func(name string, id dialect.ID, leaf ir.TypeRef) ir.HeaderDecl {
		return ir.HeaderDecl{
			Kind: ir.HeaderAlias, Name: name, SymbolID: id, HasSymbol: true,
			Symbol:  sema.SymbolID{Module: sema.Module{Origin: sema.OriginProject, Path: "Assets/Types.fcc"}, Kind: sema.KindAlias, Name: name},
			Module:  "Assets/Types.fcc",
			Payload: &ir.AliasHeaderPayload{Type: leaf},
		}
	}
	_ = strT
	file := &ir.File{
		Path: "Assets/Types.fcc", Kind: ir.HeaderFileKind,
		Headers: []ir.HeaderDecl{
			alias("AEditor", 9001, editorEnum),
			alias("AProj", 9002, projEnum),
			alias("AList", 9003, listInt),
			alias("ATuple", 9004, pair),
		},
	}
	out, bag := emit.EmitAssemblies([]*ir.File{file}, emit.Deps{
		HasEditor: true, TupleAssembly: true,
		GraphID: assembly.GraphIDFunc(nil), DisplayPath: assembly.DisplayPathFunc(),
	}, 0)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	tree := out[0].Msg.GetMessage(wire.Assembly_CustomTypeMap)
	byName := map[string]*wire.Msg{}
	var seq [][2]uint64
	for _, m := range tree.GetMessages(wire.TypeTree_TypeMap) {
		byName[m.GetString(wire.UgcType_Name)] = m
		d, _ := m.GetVar(wire.UgcType_Declare)
		id, _ := m.GetVar(wire.UgcType_ID)
		seq = append(seq, [2]uint64{d, id})
	}
	for name, want := range map[string]uint64{
		"AEditor": 503442, "AProj": 7001, "AList": 8001, "ATuple": 7002,
	} {
		m := byName[name]
		if m == nil {
			t.Fatalf("alias %s entry missing (seq %v)", name, seq)
		}
		refs := packedOf(m, wire.UgcType_AcceptTypeIDs)
		if len(refs) != 1 || refs[0] != want {
			t.Errorf("%s AcceptTypeIDs = %v, want [%d]", name, refs, want)
		}
	}
	// List<int> declare-16 entry immediately before AList.
	found := false
	for i := 0; i+1 < len(seq); i++ {
		if seq[i] == [2]uint64{16, 8001} && seq[i+1] == [2]uint64{4, 9003} {
			found = true
		}
	}
	if !found {
		t.Errorf("generic entry must precede AList (seq %v)", seq)
	}
}
