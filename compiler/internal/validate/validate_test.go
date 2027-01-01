package validate_test

// Fixtures: TestValidBundlePassesIndependentValidator and the
// negative controls — owner PropID mismatch, unresolved event,
// unresolved return type, missing graph-link dependency,
// unknown wire field, missing graph blob, unknown top-level
// file. Proof/identity/file-tamper controls live with backend,
// which owns the Proof/Identity types. Parallel determinism
// becomes bag determinism (sequential validator).

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/validate"
	"craftland/compiler/internal/wire"
)

const (
	compTypeID = 100001
	propID     = 100201
	eventID    = 100301
	enumID     = 100401
	intPin     = 3
)

func blobID(t *testing.T, path string) string {
	t.Helper()
	id, err := assembly.BlobID(nil, path)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func vvStr(s string) *wire.Msg {
	m := wire.NewMsg(wire.MsgVarValue)
	m.Set(wire.VarValue_StringValue, wire.StringValue(s))
	return m
}

func vvInt64(v uint64) *wire.Msg {
	m := wire.NewMsg(wire.MsgVarValue)
	m.Set(wire.VarValue_IsInt64, wire.VarintValue(1))
	m.Set(wire.VarValue_Int64Value, wire.VarintValue(v))
	return m
}

func buildAssembly() *wire.Msg {
	ty := wire.NewMsg(wire.MsgUgcType)
	ty.Set(wire.UgcType_ID, wire.VarintValue(compTypeID))
	ty.Set(wire.UgcType_Name, wire.StringValue("Comp"))
	prop := wire.NewMsg(wire.MsgTypeProp)
	prop.Set(wire.TypeProp_ID, wire.VarintValue(propID))
	prop.Set(wire.TypeProp_Name, wire.StringValue("Comp.Hp"))
	comp := wire.NewMsg(wire.MsgTypeComp)
	comp.Set(wire.TypeComp_ID, wire.VarintValue(compTypeID))
	comp.Set(wire.TypeComp_Props, wire.PackedValue{propID})
	tree := wire.NewMsg(wire.MsgTypeTree)
	tree.Add(wire.TypeTree_TypeMap, wire.MessageValue{Msg: ty})
	tree.Add(wire.TypeTree_CmpProps, wire.MessageValue{Msg: prop})
	tree.Add(wire.TypeTree_Components, wire.MessageValue{Msg: comp})
	en := wire.NewMsg(wire.MsgEnumType)
	en.Set(wire.EnumType_TypeID, wire.VarintValue(enumID))
	en.Set(wire.EnumType_Name, wire.StringValue("Rank"))
	ev := wire.NewMsg(wire.MsgCustomEvent)
	ev.Set(wire.CustomEvent_ID, wire.VarintValue(eventID))
	ev.Set(wire.CustomEvent_Name, wire.StringValue("MyEvent"))
	m := wire.NewMsg(wire.MsgAssembly)
	m.Set(wire.Assembly_OriginalScriptPath, wire.StringValue("./Assets/Comp.fcc"))
	m.Add(wire.Assembly_CustomTypeMap, wire.MessageValue{Msg: tree})
	m.Add(wire.Assembly_CustomEnumData, wire.MessageValue{Msg: en})
	m.Add(wire.Assembly_CustomEventData, wire.MessageValue{Msg: ev})
	return m
}

func buildMainGraph(t *testing.T) *wire.Msg {
	fn := wire.NewMsg(wire.MsgFuncCaller)
	fn.Set(wire.FuncCaller_ID, wire.StringValue("mainfn"))
	fn.Set(wire.FuncCaller_Name, wire.StringValue("Run"))
	fn.Set(wire.FuncCaller_Type, wire.VarintValue(1011))
	fn.Set(wire.FuncCaller_ReturnType, wire.VarintValue(intPin))
	field := wire.NewMsg(wire.MsgVarDef)
	field.Set(wire.VarDef_ID, wire.StringValue("field1"))
	field.Set(wire.VarDef_Name, wire.StringValue("Count"))
	field.Set(wire.VarDef_TypeID, wire.VarintValue(intPin))
	ruleCaller := wire.NewMsg(wire.MsgFuncCaller)
	ruleCaller.Set(wire.FuncCaller_Name, wire.StringValue("OnMyEvent"))
	rule := wire.NewMsg(wire.MsgRule)
	rule.Set(wire.Rule_EventType, wire.VarintValue(eventID))
	rule.Add(wire.Rule_CallerData, wire.MessageValue{Msg: ruleCaller})
	g := wire.NewMsg(wire.MsgGraph)
	g.Set(wire.Graph_ID, wire.StringValue(blobID(t, "Main.fcg")))
	g.Set(wire.Graph_Name, wire.StringValue("Main"))
	g.Add(wire.Graph_Functions, wire.MessageValue{Msg: fn})
	g.Add(wire.Graph_Variables, wire.MessageValue{Msg: field})
	g.Add(wire.Graph_Rules, wire.MessageValue{Msg: rule})
	return g
}

func buildUsesGraph(t *testing.T) *wire.Msg {
	link := wire.NewMsg(wire.MsgFuncCaller)
	link.Set(wire.FuncCaller_Name, wire.StringValue("Invoke Run"))
	link.Set(wire.FuncCaller_Type, wire.VarintValue(1012))
	link.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: vvStr("owner")})
	link.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: vvStr(blobID(t, "Main.fcg"))})
	link.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: vvStr("mainfn")})
	fn := wire.NewMsg(wire.MsgFuncCaller)
	fn.Set(wire.FuncCaller_ID, wire.StringValue("usesfn"))
	fn.Set(wire.FuncCaller_Name, wire.StringValue("Go"))
	fn.Set(wire.FuncCaller_Type, wire.VarintValue(1011))
	fn.Add(wire.FuncCaller_SubCallerData, wire.MessageValue{Msg: link})
	g := wire.NewMsg(wire.MsgGraph)
	g.Set(wire.Graph_ID, wire.StringValue(blobID(t, "Uses.fcg")))
	g.Set(wire.Graph_Name, wire.StringValue("Uses"))
	g.Add(wire.Graph_Functions, wire.MessageValue{Msg: fn})
	return g
}

type validState struct {
	files   map[string][]byte
	mainID  string
	usesID  string
	compKey string
}

func setupValid(t *testing.T) validState {
	t.Helper()
	mainID, usesID := blobID(t, "Main.fcg"), blobID(t, "Uses.fcg")
	compKey := blobID(t, "Comp.fcc") + ".fccb"
	manifest := map[string]any{
		"ScriptDepend": map[string]any{
			mainID: map[string]any{
				"Scripts":          []any{},
				"ComponentItems":   []any{float64(compTypeID)},
				"PartialPropItems": map[string]any{fmt.Sprint(compTypeID): []any{float64(propID)}},
				"EnumItems":        []any{float64(enumID)},
				"EventItems":       []any{float64(eventID)},
			},
			usesID: map[string]any{
				"Scripts":          []any{mainID},
				"ComponentItems":   []any{},
				"PartialPropItems": map[string]any{},
				"EnumItems":        []any{},
				"EventItems":       []any{},
			},
		},
		"ModuleDepend":        []any{},
		"ForceExportScripts":  map[string]any{},
		"GraphID2Path":        map[string]any{mainID: "./Assets/Main.fcg", usesID: "./Assets/Uses.fcg"},
		"ElementEnumValueIDs": map[string]any{},
	}
	manData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		assembly.ScriptManifestFileName: manData,
		compKey:                         wire.WrapBlob(wire.EncodeMsg(buildAssembly())),
		mainID:                          wire.WrapBlob(wire.EncodeMsg(buildMainGraph(t))),
		usesID:                          wire.WrapBlob(wire.EncodeMsg(buildUsesGraph(t))),
	}
	return validState{files: files, mainID: mainID, usesID: usesID, compKey: compKey}
}

func cloneFiles(in map[string][]byte) map[string][]byte {
	out := map[string][]byte{}
	for k, v := range in {
		out[k] = append([]byte(nil), v...)
	}
	return out
}

// TestMirrorMergeResolvesStockRefs pins the builtin mirror
// declaration merge (stock mirror tables): stock
// component/prop/enum references resolve from the mirror even
// though no builtin assembly is in the bundle, and allocated
// editor enum IDs (negative snapshot enums allocated locally
// by the session) resolve from the caller-supplied table.
func TestMirrorMergeResolvesStockRefs(t *testing.T) {
	st := setupValid(t)
	var negPropID int64 = -14052
	negProp := uint64(negPropID)
	manifest := fmt.Sprintf(`{
  "ScriptDepend": {
    %q: {
      "Scripts": [],
      "ComponentItems": [%d, 14],
      "PartialPropItems": {%q: [%d], "14": [%d]},
      "EnumItems": [%d, 777, 900001],
      "EventItems": [%d]
    },
    %q: {"Scripts": [%q], "ComponentItems": [], "PartialPropItems": {}, "EnumItems": [], "EventItems": []}
  },
  "ModuleDepend": [],
  "ForceExportScripts": {},
  "GraphID2Path": {%q: "./Assets/Main.fcg", %q: "./Assets/Uses.fcg"},
  "ElementEnumValueIDs": {}
}`, st.mainID, compTypeID, fmt.Sprint(compTypeID), propID, negProp, enumID, eventID, st.usesID, st.mainID, st.mainID, st.usesID)
	st.files[assembly.ScriptManifestFileName] = []byte(manifest)

	mirror := &toolchain.Mirror{
		EnumsByName: map[string]dialect.ID{"BuiltinEnum": 777},
		ComponentsByFile: map[string]map[string]toolchain.MirrorComponent{
			"StdLibrary.fcc": {"Entity": {Name: "Entity", ID: 14, Props: []toolchain.MirrorProp{{Name: "UserUID", ID: -14052}}}},
		},
	}
	// Without the mirror/allocated tables the stock refs must
	// stay unresolved (the merge is what resolves them).
	bag := validate.Validate(validate.Options{Files: st.files})
	if !bag.HasErrors() {
		t.Fatalf("stock refs resolved without mirror tables")
	}
	bag = validate.Validate(validate.Options{
		Files:          st.files,
		Mirror:         mirror,
		AllocatedEnums: map[dialect.ID]string{900001: "EResUI"},
	})
	if bag.HasErrors() {
		t.Fatalf("stock refs unresolved with mirror merge: %v", bag.Items())
	}
}

func validateFiles(files map[string][]byte) (string, bool) {
	bag := validate.Validate(validate.Options{Files: files})
	var sb strings.Builder
	for _, d := range bag.Items() {
		sb.WriteString(d.Message)
		sb.WriteString("\n")
	}
	return sb.String(), bag.HasErrors()
}

func rewriteManifest(t *testing.T, files map[string][]byte, mutate func(map[string]any)) {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(files[assembly.ScriptManifestFileName], &doc); err != nil {
		t.Fatal(err)
	}
	mutate(doc)
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	files[assembly.ScriptManifestFileName] = data
}

func dependRow(t *testing.T, doc map[string]any, gid string) map[string]any {
	t.Helper()
	dep, _ := doc["ScriptDepend"].(map[string]any)
	row, _ := dep[gid].(map[string]any)
	if row == nil {
		t.Fatalf("no ScriptDepend row for %s", gid)
	}
	return row
}

func TestValidBundlePassesValidator(t *testing.T) {
	s := setupValid(t)
	text, hasErr := validateFiles(cloneFiles(s.files))
	if hasErr {
		t.Fatalf("valid bundle rejected:\n%s", text)
	}
	// Determinism: same input, same (empty) verdict.
	if text2, hasErr2 := validateFiles(cloneFiles(s.files)); hasErr2 || text2 != text {
		t.Fatalf("nondeterministic verdict: %q vs %q", text, text2)
	}
}

// TestValidateMsgsBypassDecode pins the in-memory message
// path: when Options.Msgs supplies the messages Materialize
// just encoded, inventory/assembly loading uses them and
// never decodes the corresponding file bytes (garbage bytes
// pass); without Msgs the same garbage fails decoding.
func TestValidateMsgsBypassDecode(t *testing.T) {
	s := setupValid(t)
	files := cloneFiles(s.files)
	for name := range files {
		if name != assembly.ScriptManifestFileName {
			files[name] = []byte("garbage-not-a-blob")
		}
	}
	msgs := map[string]*wire.Msg{
		s.mainID:  buildMainGraph(t),
		s.usesID:  buildUsesGraph(t),
		s.compKey: buildAssembly(),
	}
	if bag := validate.Validate(validate.Options{Files: files, Msgs: msgs}); bag.HasErrors() {
		t.Fatalf("validate with supplied Msgs rejected garbage-bytes bundle:\n%v", bag.Items())
	}
	if bag := validate.Validate(validate.Options{Files: files}); !bag.HasErrors() {
		t.Fatal("garbage bundle without Msgs must fail decoding")
	}
}

// TestDerivedIDOptionResolvesFuncClassReturnType pins the
// session-injected derived table: a func-class derived ID in
// ReturnType (stock probe P8 shape) resolves only when the
// allocator derived table is supplied, mirroring the negative
// "unresolved return type" control without the option.
func TestDerivedIDOptionResolvesFuncClassReturnType(t *testing.T) {
	s := setupValid(t)
	files := cloneFiles(s.files)
	g := wire.DecodeMsg(wire.UnwrapBlob(files[s.mainID]), wire.MsgGraph)
	fn := g.GetMessages(wire.Graph_Functions)[0]
	fn.Set(wire.FuncCaller_ReturnType, wire.VarintValue(99998))
	files[s.mainID] = wire.WrapBlob(wire.EncodeMsg(g))
	bag := validate.Validate(validate.Options{
		Files:      files,
		DerivedIDs: map[dialect.ID]string{99998: "runtime:func:{...}"},
	})
	if bag.HasErrors() {
		t.Fatalf("derived func-class return type must resolve via DerivedIDs: %v", bag.Items())
	}
}

func TestNegativeControls(t *testing.T) {
	s := setupValid(t)
	cases := []struct {
		name   string
		mutate func(files map[string][]byte)
		want   string
	}{
		{
			name: "owner PropID mismatch",
			mutate: func(files map[string][]byte) {
				rewriteManifest(t, files, func(doc map[string]any) {
					dependRow(t, doc, s.mainID)["PartialPropItems"] =
						map[string]any{fmt.Sprint(compTypeID + 777777): []any{float64(propID)}}
				})
			},
			want: "does not belong to owner",
		},
		{
			name: "unresolved event declaration",
			mutate: func(files map[string][]byte) {
				rewriteManifest(t, files, func(doc map[string]any) {
					dependRow(t, doc, s.mainID)["EventItems"] = []any{float64(99999)}
				})
			},
			want: "EventItems has no declaration",
		},
		{
			name: "unresolved return type",
			mutate: func(files map[string][]byte) {
				g := wire.DecodeMsg(wire.UnwrapBlob(files[s.mainID]), wire.MsgGraph)
				fn := g.GetMessages(wire.Graph_Functions)[0]
				fn.Set(wire.FuncCaller_ReturnType, wire.VarintValue(99998))
				files[s.mainID] = wire.WrapBlob(wire.EncodeMsg(g))
			},
			want: "unresolved return type",
		},
		{
			name: "missing graph link dependency",
			mutate: func(files map[string][]byte) {
				rewriteManifest(t, files, func(doc map[string]any) {
					delete(dependRow(t, doc, s.usesID), "Scripts")
				})
			},
			want: "missing from Scripts dependency",
		},
		{
			name: "unknown wire field",
			mutate: func(files map[string][]byte) {
				inner := wire.UnwrapBlob(files[s.mainID])
				tampered := append(append([]byte(nil), inner...),
					wire.EncodeFields([]wire.RawField{{Num: 99, Wire: 0, Var: 1}})...)
				files[s.mainID] = wire.WrapBlob(tampered)
			},
			want: "unknown Graph field",
		},
		{
			name: "missing graph blob",
			mutate: func(files map[string][]byte) {
				delete(files, s.usesID)
			},
			want: "missing graph blob",
		},
		{
			name: "unknown top-level file",
			mutate: func(files map[string][]byte) {
				files["junk.txt"] = []byte("x")
			},
			want: "unreferenced graph blob",
		},
		{
			name: "force export unknown graph",
			mutate: func(files map[string][]byte) {
				rewriteManifest(t, files, func(doc map[string]any) {
					doc["ForceExportScripts"] = map[string]any{"bogus-graph": []any{"bogus-graph"}}
				})
			},
			want: "ForceExportScripts references unknown graph",
		},
		{
			name: "force export unknown script item",
			mutate: func(files map[string][]byte) {
				rewriteManifest(t, files, func(doc map[string]any) {
					doc["ForceExportScripts"] = map[string]any{s.mainID: []any{"bogus-script"}}
				})
			},
			want: "ForceExportScripts references unknown script",
		},
		{
			name: "unknown manifest field",
			mutate: func(files map[string][]byte) {
				rewriteManifest(t, files, func(doc map[string]any) {
					doc["BogusField"] = 1
				})
			},
			want: "manifest",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := cloneFiles(s.files)
			tc.mutate(files)
			text, hasErr := validateFiles(files)
			if !hasErr {
				t.Fatalf("mutation accepted, want rejection containing %q", tc.want)
			}
			if !strings.Contains(text, tc.want) {
				t.Fatalf("rejection %q does not contain %q", text, tc.want)
			}
		})
	}
}

// TestVarDefNestedRoleRejection pins checkVVRoles: a role
// violation nested inside a variable's List/Map value (not a
// direct caller) rejects under a role profile and is inert
// without one.
func TestVarDefNestedRoleRejection(t *testing.T) {
	s := setupValid(t)
	files := cloneFiles(s.files)
	g := wire.DecodeMsg(wire.UnwrapBlob(files[s.mainID]), wire.MsgGraph)
	field := g.GetMessages(wire.Graph_Variables)[0]
	callerIn := func() *wire.Msg {
		vv := wire.NewMsg(wire.MsgVarValue)
		fc := wire.NewMsg(wire.MsgFuncCaller)
		fc.Set(wire.FuncCaller_Name, wire.StringValue("Invoke SetIt"))
		fc.Set(wire.FuncCaller_Type, wire.VarintValue(enumID))
		fc.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: vvInt64(100999)})
		vv.Add(wire.VarValue_FuncValue, wire.MessageValue{Msg: fc})
		return vv
	}
	listVV := wire.NewMsg(wire.MsgVarValue)
	listVV.Add(wire.VarValue_ListValue, wire.MessageValue{Msg: callerIn()})
	mapVV := wire.NewMsg(wire.MsgVarValue)
	mv := wire.NewMsg(wire.MsgMapValue)
	mv.Add(wire.MapValue_Keys, wire.MessageValue{Msg: vvStr("k")})
	mv.Add(wire.MapValue_Values, wire.MessageValue{Msg: callerIn()})
	mapVV.Set(wire.VarValue_MapValue, wire.MessageValue{Msg: mv})
	field.Set(wire.VarDef_Value, wire.MessageValue{Msg: listVV})
	files[s.mainID] = wire.WrapBlob(wire.EncodeMsg(g))

	bag := validate.Validate(validate.Options{Files: files})
	if bag.HasErrors() {
		t.Fatalf("without role profile the nested operand must be inert: %v", bag.Items())
	}
	bag = validate.Validate(validate.Options{
		Files: files,
		Roles: map[uint64]assembly.OperandRole{enumID: {Space: assembly.SpaceProp, Position: 0}},
	})
	found := false
	for _, d := range bag.Items() {
		if strings.Contains(d.Message, "unbound property operand") {
			found = true
		}
	}
	if !found {
		t.Fatalf("nested vardef role profile did not reject: %v", bag.Items())
	}

	// Map-nested variant exercises the MapValue branches.
	files2 := cloneFiles(s.files)
	g3 := wire.DecodeMsg(wire.UnwrapBlob(files2[s.mainID]), wire.MsgGraph)
	g3.GetMessages(wire.Graph_Variables)[0].Set(wire.VarDef_Value, wire.MessageValue{Msg: mapVV})
	files2[s.mainID] = wire.WrapBlob(wire.EncodeMsg(g3))
	bag = validate.Validate(validate.Options{
		Files: files2,
		Roles: map[uint64]assembly.OperandRole{enumID: {Space: assembly.SpaceProp, Position: 0}},
	})
	found = false
	for _, d := range bag.Items() {
		if strings.Contains(d.Message, "unbound property operand") {
			found = true
		}
	}
	if !found {
		t.Fatalf("map-nested vardef role profile did not reject: %v", bag.Items())
	}
}

// ugcType builds one TypeMap entry for the alias/generic controls.
func ugcType(id uint64, name string, declare uint64) *wire.Msg {
	ty := wire.NewMsg(wire.MsgUgcType)
	ty.Set(wire.UgcType_ID, wire.VarintValue(id))
	if name != "" {
		ty.Set(wire.UgcType_Name, wire.StringValue(name))
	}
	ty.Set(wire.UgcType_Declare, wire.VarintValue(declare))
	return ty
}

func addTypeMapEntry(t *testing.T, files map[string][]byte, key string, ty *wire.Msg) {
	t.Helper()
	m := wire.DecodeMsg(wire.UnwrapBlob(files[key]), wire.MsgAssembly)
	tree := m.GetMessages(wire.Assembly_CustomTypeMap)[0]
	tree.Add(wire.TypeTree_TypeMap, wire.MessageValue{Msg: ty})
	files[key] = wire.WrapBlob(wire.EncodeMsg(m))
}

// TestGenericAndAliasControls pins the generic-declaration
// naming and alias-relation paths: a structural generic
// declaration and a named alias over a scalar pin validate
// clean; a cyclic alias pair validates clean (stock accepts
// cyclic aliases), and an alias over an unknown type rejects.
func TestGenericAndAliasControls(t *testing.T) {
	s := setupValid(t)

	t.Run("valid generic and alias pass", func(t *testing.T) {
		files := cloneFiles(s.files)
		gen := ugcType(100501, "", 16)
		gen.Set(wire.UgcType_GenericsID, wire.VarintValue(1))
		gen.Set(wire.UgcType_T0ID, wire.VarintValue(intPin))
		addTypeMapEntry(t, files, s.compKey, gen)
		alias := ugcType(100502, "MyAlias", 4)
		alias.Set(wire.UgcType_BaseTypeIDs, wire.PackedValue{intPin})
		addTypeMapEntry(t, files, s.compKey, alias)
		if text, hasErr := validateFiles(files); hasErr {
			t.Fatalf("valid generic/alias rejected:\n%s", text)
		}
	})

	t.Run("cyclic alias tolerated", func(t *testing.T) {
		// Stock accepts cyclic alias declarations (unused
		// or used as types; probe 2026-12-31), so a cycle
		// in the alias relation is not a validation error.
		files := cloneFiles(s.files)
		a := ugcType(100502, "CycA", 4)
		a.Set(wire.UgcType_BaseTypeIDs, wire.PackedValue{100503})
		b := ugcType(100503, "CycB", 4)
		b.Set(wire.UgcType_BaseTypeIDs, wire.PackedValue{100502})
		addTypeMapEntry(t, files, s.compKey, a)
		addTypeMapEntry(t, files, s.compKey, b)
		if text, hasErr := validateFiles(files); hasErr {
			t.Fatalf("cyclic alias rejected: %s", text)
		}
	})

	t.Run("alias unknown reference rejects", func(t *testing.T) {
		files := cloneFiles(s.files)
		a := ugcType(100502, "Dangling", 4)
		a.Set(wire.UgcType_BaseTypeIDs, wire.PackedValue{99997})
		addTypeMapEntry(t, files, s.compKey, a)
		text, hasErr := validateFiles(files)
		if !hasErr || !strings.Contains(text, "references unknown type") {
			t.Fatalf("dangling alias verdict = %q/%v, want unknown-type rejection", text, hasErr)
		}
	})
}

// TestExternalGraphLinkControls pins validateExternalGraphLink
// and the editor merge: a GetGraphField whose receiver is the
// parameterless Invoke GetGlobalEntity and whose field
// registration ID belongs to an editor-registered graph
// passes; bogus field, wrong receiver, and a function-call op
// to the external graph reject. Opcode literals mirror
// dialect rows (GetGraphField 2003, GlobalEntity 10002).
func TestExternalGraphLinkControls(t *testing.T) {
	s := setupValid(t)
	ed := &toolchain.EditorSnapshot{
		Components: map[string]dialect.ID{"EdComp": 200001},
		Types:      map[string]dialect.ID{"EdType": 200002},
		EnumIDs:    map[string]dialect.ID{"EdEnum": 200003},
		Graphs: map[string]toolchain.EditorGraph{
			"lib\x00Ext": {ID: "extgraph", FieldIDs: map[string]string{"Field": "fieldReg"}},
		},
	}
	build := func(op uint64, hostName string, at string) map[string][]byte {
		files := cloneFiles(s.files)
		host := wire.NewMsg(wire.MsgFuncCaller)
		host.Set(wire.FuncCaller_Type, wire.VarintValue(10002))
		host.Set(wire.FuncCaller_Name, wire.StringValue(hostName))
		hostVV := wire.NewMsg(wire.MsgVarValue)
		hostVV.Add(wire.VarValue_FuncValue, wire.MessageValue{Msg: host})
		link := wire.NewMsg(wire.MsgFuncCaller)
		link.Set(wire.FuncCaller_Name, wire.StringValue("Invoke Field"))
		link.Set(wire.FuncCaller_Type, wire.VarintValue(op))
		link.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: hostVV})
		link.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: vvStr("extgraph")})
		link.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: vvStr(at)})
		fn := wire.NewMsg(wire.MsgFuncCaller)
		fn.Set(wire.FuncCaller_ID, wire.StringValue("usesfn"))
		fn.Set(wire.FuncCaller_Name, wire.StringValue("Go"))
		fn.Set(wire.FuncCaller_Type, wire.VarintValue(1011))
		fn.Add(wire.FuncCaller_SubCallerData, wire.MessageValue{Msg: link})
		g := wire.NewMsg(wire.MsgGraph)
		g.Set(wire.Graph_ID, wire.StringValue(s.usesID))
		g.Set(wire.Graph_Name, wire.StringValue("Uses"))
		g.Add(wire.Graph_Functions, wire.MessageValue{Msg: fn})
		files[s.usesID] = wire.WrapBlob(wire.EncodeMsg(g))
		return files
	}
	validateEd := func(files map[string][]byte) (string, bool) {
		bag := validate.Validate(validate.Options{Files: files, Editor: ed})
		var sb strings.Builder
		for _, d := range bag.Items() {
			sb.WriteString(d.Message)
			sb.WriteString("\n")
		}
		return sb.String(), bag.HasErrors()
	}
	if text, hasErr := validateEd(build(2003, "Invoke GetGlobalEntity", "fieldReg")); hasErr {
		t.Fatalf("valid external graph link rejected:\n%s", text)
	}
	for name, tc := range map[string]struct {
		op       uint64
		hostName string
		at       string
		want     string
	}{
		"bogus field":    {2003, "Invoke GetGlobalEntity", "bogus", "invalid external graph field reference"},
		"wrong receiver": {2003, "Invoke GetLocal", "fieldReg", "invalid external graph receiver"},
		"function op":    {1012, "Invoke GetGlobalEntity", "fieldReg", "invalid external graph field reference"},
	} {
		text, hasErr := validateEd(build(tc.op, tc.hostName, tc.at))
		if !hasErr || !strings.Contains(text, tc.want) {
			t.Errorf("%s: verdict = %q/%v, want %q", name, text, hasErr, tc.want)
		}
	}
	// Without the editor snapshot the same link is unknown.
	if text, hasErr := validateFiles(build(2003, "Invoke GetGlobalEntity", "fieldReg")); !hasErr ||
		!strings.Contains(text, "unknown graph link target") {
		t.Errorf("no-editor verdict = %q/%v, want unknown graph link target", text, hasErr)
	}
}

// TestCallerRoleRejection pins the operand-role profile path:
// a boxed-int64 prop operand outside the graph's allowed set
// rejects only when a role profile is supplied.
func TestCallerRoleRejection(t *testing.T) {
	s := setupValid(t)
	files := cloneFiles(s.files)
	g := wire.DecodeMsg(wire.UnwrapBlob(files[s.mainID]), wire.MsgGraph)
	fn := g.GetMessages(wire.Graph_Functions)[0]
	caller := wire.NewMsg(wire.MsgFuncCaller)
	caller.Set(wire.FuncCaller_Name, wire.StringValue("Invoke SetIt"))
	caller.Set(wire.FuncCaller_Type, wire.VarintValue(enumID))
	caller.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: vvInt64(100999)})
	fn.Add(wire.FuncCaller_SubCallerData, wire.MessageValue{Msg: caller})
	files[s.mainID] = wire.WrapBlob(wire.EncodeMsg(g))

	bag := validate.Validate(validate.Options{Files: files})
	if bag.HasErrors() {
		t.Fatalf("without role profile the operand must be inert: %v", bag.Items())
	}
	bag = validate.Validate(validate.Options{
		Files: files,
		Roles: map[uint64]assembly.OperandRole{enumID: {Space: assembly.SpaceProp, Position: 0}},
	})
	found := false
	for _, d := range bag.Items() {
		if strings.Contains(d.Message, "unbound property operand") {
			found = true
		}
	}
	if !found {
		t.Fatalf("role profile did not reject unbound prop operand: %v", bag.Items())
	}
}
