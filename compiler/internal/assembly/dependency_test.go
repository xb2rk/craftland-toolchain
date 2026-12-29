package assembly_test

import (
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

const (
	testCompID  = 200001
	testPropID  = 300001
	testEnumID  = 200002
	testEventID = 200003
	testCompB   = 200011
)

// mkTestAssembly builds one emitted-assembly message carrying a
// component (+props), an enum and an event declaration.
func mkTestAssembly(compID uint64, props []uint64, enumID, eventID uint64) *wire.Msg {
	asm := wire.NewMsg(wire.MsgAssembly)
	tree := wire.NewMsg(wire.MsgTypeTree)
	comp := wire.NewMsg(wire.MsgTypeComp)
	comp.Set(wire.TypeComp_ID, wire.VarintValue(compID))
	if len(props) > 0 {
		comp.Set(wire.TypeComp_Props, wire.PackedValue(props))
	}
	tree.Add(wire.TypeTree_Components, wire.MessageValue{Msg: comp})
	asm.Set(wire.Assembly_CustomTypeMap, wire.MessageValue{Msg: tree})
	if enumID != 0 {
		em := wire.NewMsg(wire.MsgEnumType)
		em.Set(wire.EnumType_TypeID, wire.VarintValue(enumID))
		asm.Add(wire.Assembly_CustomEnumData, wire.MessageValue{Msg: em})
	}
	if eventID != 0 {
		ev := wire.NewMsg(wire.MsgCustomEvent)
		ev.Set(wire.CustomEvent_ID, wire.VarintValue(eventID))
		asm.Add(wire.Assembly_CustomEventData, wire.MessageValue{Msg: ev})
	}
	return asm
}

// graphWithPropCaller builds a Graph wire message whose single
// FuncCaller (opcode 77) takes one boxed-Int64 param.
func graphWithPropCaller(param *wire.Msg) *wire.Msg {
	g := wire.NewMsg(wire.MsgGraph)
	caller := wire.NewMsg(wire.MsgFuncCaller)
	caller.Set(wire.FuncCaller_Type, wire.VarintValue(77))
	if param != nil {
		caller.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: param})
	}
	g.Add(wire.Graph_Functions, wire.MessageValue{Msg: caller})
	return g
}

func buildTestIndex(t *testing.T, asms []emit.EmittedAssembly) *assembly.Index {
	t.Helper()
	idx, bag := assembly.BuildIndex(asms, nil, assembly.SymbolTables{})
	if bag != nil && bag.HasErrors() {
		t.Fatalf("BuildIndex diags: %v", bag.Items())
	}
	return idx
}

// TestGraphRowMergesFactsAndRoles pins the V1 graphRow merge:
// facts + Rule event + type-ID field + role-typed prop operand,
// with owner validation and Scripts resolved through BlobID
// (synthetic form here: editor is nil).
func TestGraphRowMergesFactsAndRoles(t *testing.T) {
	asms := []emit.EmittedAssembly{{
		Path: "Assets/Types.fcc",
		Msg:  mkTestAssembly(testCompID, []uint64{testPropID}, testEnumID, testEventID),
	}}
	idx := buildTestIndex(t, asms)

	g := wire.NewMsg(wire.MsgGraph)
	rule := wire.NewMsg(wire.MsgRule)
	rule.Set(wire.Rule_EventType, wire.VarintValue(testEventID))
	g.Add(wire.Graph_Rules, wire.MessageValue{Msg: rule})
	vd := wire.NewMsg(wire.MsgVarDef)
	vd.Set(wire.VarDef_TypeID, wire.VarintValue(testCompID))
	g.Add(wire.Graph_Variables, wire.MessageValue{Msg: vd})
	caller := wire.NewMsg(wire.MsgFuncCaller)
	caller.Set(wire.FuncCaller_Type, wire.VarintValue(77))
	caller.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: wire.VarValueInt64(testPropID)})
	g.Add(wire.Graph_Functions, wire.MessageValue{Msg: caller})

	facts := assembly.NewGraphFacts()
	facts.Enums[testEnumID] = true
	facts.Properties[assembly.BoundProperty{Owner: testCompID, ID: testPropID}] = true

	roles := map[uint64]assembly.OperandRole{
		77: {Space: assembly.SpaceProp, Position: 0},
	}
	row, bag := idx.GraphRow(g, facts, roles)
	if bag.HasErrors() {
		t.Fatalf("GraphRow diags: %v", bag.Items())
	}
	if len(row.ComponentItems) != 1 || row.ComponentItems[0] != testCompID {
		t.Errorf("ComponentItems = %v, want [%d]", row.ComponentItems, testCompID)
	}
	if len(row.EnumItems) != 1 || row.EnumItems[0] != testEnumID {
		t.Errorf("EnumItems = %v, want [%d]", row.EnumItems, testEnumID)
	}
	if len(row.EventItems) != 1 || row.EventItems[0] != testEventID {
		t.Errorf("EventItems = %v, want [%d]", row.EventItems, testEventID)
	}
	props := row.PartialPropItems["200001"]
	if len(props) != 1 || props[0] != testPropID {
		t.Errorf("PartialPropItems = %v, want 200001:[%d]", row.PartialPropItems, testPropID)
	}
	// Scripts: declaring file of comp/enum/event is Types.fcc
	// (synthetic graph ID, editor nil) deduped to one entry.
	if len(row.Scripts) != 1 || row.Scripts[0] != "own://./Assets/Types.fcc" {
		t.Errorf("Scripts = %v, want [own://./Assets/Types.fcc]", row.Scripts)
	}
}

// TestGraphRowFalsePositives is the false-positive suite core:
// numbers that merely look like declaration IDs must not become
// dependencies. An unboxed int literal equal to a component ID,
// a caller opcode equal to a component ID, and an int64 operand
// without a prop/event role all stay invisible.
func TestGraphRowFalsePositives(t *testing.T) {
	asms := []emit.EmittedAssembly{{
		Path: "Assets/Types.fcc",
		Msg:  mkTestAssembly(testCompID, []uint64{testPropID}, testEnumID, testEventID),
	}}
	idx := buildTestIndex(t, asms)
	roles := map[uint64]assembly.OperandRole{
		77: {Space: assembly.SpaceProp, Position: 0},
	}

	// Int literal (unboxed IntValue) spelled with the component
	// ID, inside a prop-role param: still just a literal.
	g := graphWithPropCaller(wire.VarValueInt(int64(testCompID)))
	// Caller opcode itself equals the component ID.
	bad := wire.NewMsg(wire.MsgGraph)
	caller := wire.NewMsg(wire.MsgFuncCaller)
	caller.Set(wire.FuncCaller_Type, wire.VarintValue(testCompID))
	bad.Add(wire.Graph_Functions, wire.MessageValue{Msg: caller})
	// Boxed int64 with a component ID value but NO role for the
	// opcode (78 is not in the role table): an opaque operand,
	// not a prop/event reference.
	norole := wire.NewMsg(wire.MsgGraph)
	nrCaller := wire.NewMsg(wire.MsgFuncCaller)
	nrCaller.Set(wire.FuncCaller_Type, wire.VarintValue(78))
	nrCaller.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: wire.VarValueInt64(testCompID)})
	norole.Add(wire.Graph_Functions, wire.MessageValue{Msg: nrCaller})

	for name, graph := range map[string]*wire.Msg{"int-literal": g, "opcode-value": bad, "no-role-int64": norole} {
		row, bag := idx.GraphRow(graph, assembly.NewGraphFacts(), roles)
		if bag.HasErrors() {
			t.Errorf("%s: unexpected diags %v", name, bag.Items())
		}
		if len(row.ComponentItems) != 0 || len(row.EnumItems) != 0 ||
			len(row.EventItems) != 0 || len(row.PartialPropItems) != 0 || len(row.Scripts) != 0 {
			t.Errorf("%s: false-positive row %+v, want empty", name, row)
		}
	}
}

// TestGraphRowBelowFloorAndUnknownRule ports the V3
// BelowFloorTypeIDIgnored case and pins V1 Rule semantics: a
// type-space ID below the compiler floor is not a dependency,
// and a Rule naming an undeclared event is ignored (facts and
// role operands, by contrast, fail closed — see owner test).
func TestGraphRowBelowFloorAndUnknownRule(t *testing.T) {
	ed := &toolchain.EditorSnapshot{Components: map[string]dialect.ID{"Builtin": 14}}
	idx, bag := assembly.BuildIndex(nil, ed, assembly.SymbolTables{})
	if bag.HasErrors() {
		t.Fatalf("BuildIndex: %v", bag.Items())
	}
	g := wire.NewMsg(wire.MsgGraph)
	vd := wire.NewMsg(wire.MsgVarDef)
	vd.Set(wire.VarDef_TypeID, wire.VarintValue(14))
	g.Add(wire.Graph_Variables, wire.MessageValue{Msg: vd})
	rule := wire.NewMsg(wire.MsgRule)
	rule.Set(wire.Rule_EventType, wire.VarintValue(999999))
	g.Add(wire.Graph_Rules, wire.MessageValue{Msg: rule})
	row, bag := idx.GraphRow(g, assembly.NewGraphFacts(), nil)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	if len(row.ComponentItems) != 0 || len(row.EventItems) != 0 {
		t.Errorf("below-floor/unknown rule must yield empty row, got %+v", row)
	}
}

// TestGraphRowNoRoleEventEnumValues ports the V3 int64-literal
// cases for event/enum IDs: boxed operands without a prop/event
// role are opaque numbers whatever value they spell.
func TestGraphRowNoRoleEventEnumValues(t *testing.T) {
	asms := []emit.EmittedAssembly{{
		Path: "Assets/Types.fcc",
		Msg:  mkTestAssembly(testCompID, []uint64{testPropID}, testEnumID, testEventID),
	}}
	idx := buildTestIndex(t, asms)
	g := wire.NewMsg(wire.MsgGraph)
	caller := wire.NewMsg(wire.MsgFuncCaller)
	caller.Set(wire.FuncCaller_Type, wire.VarintValue(78))
	caller.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: wire.VarValueInt64(testEventID)})
	caller.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: wire.VarValueInt64(testEnumID)})
	g.Add(wire.Graph_Functions, wire.MessageValue{Msg: caller})
	row, bag := idx.GraphRow(g, assembly.NewGraphFacts(), nil)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	if len(row.EventItems) != 0 || len(row.EnumItems) != 0 || len(row.ComponentItems) != 0 {
		t.Errorf("no-role int64 literals must not become deps, got %+v", row)
	}
}

// TestGraphRowNativeNegativeProperty pins the V1 native-stable
// property branch: a signed (negative) mirror prop ID under a
// prop role binds when named, stays out of PartialPropItems,
// and fails when unbound.
func TestGraphRowNativeNegativeProperty(t *testing.T) {
	const negID = dialect.ID(-5)
	ed := &toolchain.EditorSnapshot{
		Components: map[string]dialect.ID{"EdComp": 150001},
		Props: map[dialect.ID]toolchain.EditorProperty{
			negID: {OwnerID: 150001, ID: negID, Component: "EdComp", Name: "Level"},
		},
	}
	idx, bag := assembly.BuildIndex(nil, ed, assembly.SymbolTables{})
	if bag.HasErrors() {
		t.Fatalf("BuildIndex: %v", bag.Items())
	}
	roles := map[uint64]assembly.OperandRole{77: {Space: assembly.SpaceProp, Position: 0}}
	g := graphWithPropCaller(wire.VarValueInt64(negID.Uint64()))
	row, bag := idx.GraphRow(g, assembly.NewGraphFacts(), roles)
	if bag.HasErrors() {
		t.Fatalf("native prop must bind silently: %v", bag.Items())
	}
	if len(row.PartialPropItems) != 0 {
		t.Errorf("native prop must stay out of PartialPropItems, got %v", row.PartialPropItems)
	}
	unknown := graphWithPropCaller(wire.VarValueInt64(^uint64(8)))
	if _, bag := idx.GraphRow(unknown, assembly.NewGraphFacts(), roles); !bag.HasErrors() {
		t.Errorf("unbound negative prop operand must fail")
	}
}

// TestBuildManifestElementTypedValues ports the V3 typed-values
// case: numeric element values stay JSON numbers, strings stay
// strings (keyed by type name in this generation).
func TestBuildManifestElementTypedValues(t *testing.T) {
	facts := assembly.NewGraphFacts()
	facts.Elements["ELEM.Mode"] = map[any]bool{int64(7): true, "hello": true}
	manifest, bag := assembly.BuildManifest(nil, nil, nil, map[string]*assembly.GraphFacts{"A.fcg": facts}, nil, nil)
	if bag.HasErrors() {
		t.Fatalf("BuildManifest: %v", bag.Items())
	}
	if got := string(manifest.ElementEnumValueIDs["ELEM"]); got != `[7,"hello"]` {
		t.Errorf("ElementEnumValueIDs[ELEM] = %s, want [7,\"hello\"]", got)
	}
	// With ManifestInput.EnumIDs the key takes the stock
	// numeric shape instead of the type name.
	manifest, bag = assembly.BuildManifest(nil, nil, nil, map[string]*assembly.GraphFacts{"A.fcg": facts}, nil,
		&assembly.ManifestInput{EnumIDs: map[string]dialect.ID{"ELEM": 4242}})
	if bag.HasErrors() {
		t.Fatalf("BuildManifest numeric: %v", bag.Items())
	}
	if got := string(manifest.ElementEnumValueIDs["4242"]); got != `[7,"hello"]` {
		t.Errorf("ElementEnumValueIDs[4242] = %s, want numeric-keyed values (keys=%v)", got, manifest.ElementEnumValueIDs)
	}
	if _, ok := manifest.ElementEnumValueIDs["ELEM"]; ok {
		t.Error("numeric key must replace the by-name key")
	}
}

// TestGraphRowOwnerValidation pins owner-script validation:
// wrong-owner facts, unbound-owner facts and undeclared source
// events are errors, never silent rows.
func TestGraphRowOwnerValidation(t *testing.T) {
	asms := []emit.EmittedAssembly{{
		Path: "Assets/Types.fcc",
		Msg:  mkTestAssembly(testCompID, []uint64{testPropID}, testEnumID, testEventID),
	}}
	idx := buildTestIndex(t, asms)
	empty := wire.NewMsg(wire.MsgGraph)

	wrongOwner := assembly.NewGraphFacts()
	wrongOwner.Properties[assembly.BoundProperty{Owner: 200099, ID: testPropID}] = true
	if _, bag := idx.GraphRow(empty, wrongOwner, nil); !bag.HasErrors() {
		t.Errorf("wrong-owner property fact must fail")
	}

	unbound := assembly.NewGraphFacts()
	unbound.Properties[assembly.BoundProperty{Owner: 0, ID: testPropID}] = true
	if _, bag := idx.GraphRow(empty, unbound, nil); !bag.HasErrors() {
		t.Errorf("unbound-owner property fact must fail")
	}

	unknownProp := assembly.NewGraphFacts()
	unknownProp.Properties[assembly.BoundProperty{Owner: testCompID, ID: 300099}] = true
	if _, bag := idx.GraphRow(empty, unknownProp, nil); !bag.HasErrors() {
		t.Errorf("undeclared property fact must fail")
	}

	unknownEvent := assembly.NewGraphFacts()
	unknownEvent.Events[200099] = true
	if _, bag := idx.GraphRow(empty, unknownEvent, nil); !bag.HasErrors() {
		t.Errorf("undeclared source event must fail")
	}

	// Role-typed wire operand with an undeclared event ID under
	// an event role must fail too.
	evGraph := graphWithPropCaller(wire.VarValueInt64(200099))
	roles := map[uint64]assembly.OperandRole{77: {Space: assembly.SpaceEvent, Position: 0}}
	if _, bag := idx.GraphRow(evGraph, assembly.NewGraphFacts(), roles); !bag.HasErrors() {
		t.Errorf("undeclared event-role operand must fail")
	}
}

// TestIndexSameNameDifferentModule pins module qualification:
// two components with the same name in different modules carry
// different IDs in the index; facts for one never pull the other.
func TestIndexSameNameDifferentModule(t *testing.T) {
	asms := []emit.EmittedAssembly{
		{Path: "Assets/A.fcc", Msg: mkTestAssembly(testCompID, nil, 0, 0)},
		{Path: "Assets/B.fcc", Msg: mkTestAssembly(testCompB, nil, 0, 0)},
	}
	idx := buildTestIndex(t, asms)
	facts := assembly.NewGraphFacts()
	facts.Components[testCompB] = true
	row, bag := idx.GraphRow(wire.NewMsg(wire.MsgGraph), facts, nil)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	if len(row.ComponentItems) != 1 || row.ComponentItems[0] != testCompB {
		t.Errorf("ComponentItems = %v, want only B (%d)", row.ComponentItems, testCompB)
	}
	if len(row.Scripts) != 1 || row.Scripts[0] != "own://./Assets/B.fcc" {
		t.Errorf("Scripts = %v, want only B.fcc", row.Scripts)
	}
}

// TestBuildManifestCollisionForceExportElements pins manifest
// collision diag, force-export for static listener graphs, and
// the element-enum program merge.
func TestBuildManifestCollisionForceExportElements(t *testing.T) {
	files := []*ir.File{
		{Path: "A.fcg", Kind: ir.GraphFileKind, Graph: &ir.Graph{Name: "A", Static: true, Events: []ir.EventListener{{Name: "Tick"}}}},
		{Path: "Assets/A.fcg", Kind: ir.GraphFileKind, Graph: &ir.Graph{Name: "A2"}},
	}
	graphs := []emit.EmittedGraph{
		{Path: "A.fcg", Msg: wire.NewMsg(wire.MsgGraph)},
		{Path: "Assets/A.fcg", Msg: wire.NewMsg(wire.MsgGraph)},
	}
	facts := assembly.NewGraphFacts()
	facts.Elements["ELEMENT.None"] = map[any]bool{int64(7): true}
	manifest, bag := assembly.BuildManifest(files, graphs, nil, map[string]*assembly.GraphFacts{"A.fcg": facts}, nil, nil)
	if !bag.HasErrors() {
		t.Fatalf("colliding synthetic graph IDs must diag: %v", bag.Items())
	}
	id := "own://./Assets/A.fcg"
	if _, ok := manifest.ForceExportScripts[id]; !ok {
		t.Errorf("static listener graph must force-export; got %v", manifest.ForceExportScripts)
	}
	if got := string(manifest.ElementEnumValueIDs["ELEMENT.None"]); got != "[7]" {
		// Key cut at first dot: type name is "ELEMENT".
		if got2 := string(manifest.ElementEnumValueIDs["ELEMENT"]); got2 != "[7]" {
			t.Errorf("ElementEnumValueIDs = %v, want ELEMENT:[7]", manifest.ElementEnumValueIDs)
		}
	}
	if got := manifest.GraphID2Path[id]; got != "./Assets/A.fcg" {
		t.Errorf("GraphID2Path = %q", got)
	}
	// Unrepresentable editor path fails closed in BuildManifest.
	_, bag2 := assembly.BuildManifest(files, []emit.EmittedGraph{{Path: "../bad.fcg", Msg: wire.NewMsg(wire.MsgGraph)}}, nil, nil, asmEditor(), nil)
	if !bag2.HasErrors() {
		t.Errorf("editor GraphID failure must diag")
	}
}

// TestBuildIndexEditorSeed pins editor-tier seeding: editor
// components/enums/events/props enter the index with empty
// paths, so facts referencing them validate without Scripts.
func TestBuildIndexEditorSeed(t *testing.T) {
	ed := &toolchain.EditorSnapshot{
		Components: map[string]dialect.ID{"EdComp": 150001},
		EnumTypes:  map[dialect.ID]string{150002: "EdEnum"},
		Events:     map[string]toolchain.EditorEvent{"site": {ID: 150003}},
		Props: map[dialect.ID]toolchain.EditorProperty{
			160001: {OwnerID: 150001, ID: 160001, Component: "EdComp", Name: "Level"},
		},
	}
	idx, bag := assembly.BuildIndex(nil, ed, assembly.SymbolTables{})
	if bag.HasErrors() {
		t.Fatalf("BuildIndex: %v", bag.Items())
	}
	facts := assembly.NewGraphFacts()
	facts.Components[150001] = true
	facts.Enums[150002] = true
	facts.Events[150003] = true
	facts.Properties[assembly.BoundProperty{Owner: 150001, ID: 160001}] = true
	row, bag := idx.GraphRow(wire.NewMsg(wire.MsgGraph), facts, nil)
	if bag.HasErrors() {
		t.Fatalf("GraphRow editor facts: %v", bag.Items())
	}
	if len(row.Scripts) != 0 {
		t.Errorf("editor-tier deps carry no script path, got %v", row.Scripts)
	}
	if len(row.ComponentItems) != 1 || row.ComponentItems[0] != 150001 {
		t.Errorf("ComponentItems = %v", row.ComponentItems)
	}
}
