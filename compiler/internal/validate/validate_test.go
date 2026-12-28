package validate_test

// Fixture map (V1 internal/validate/validate_test.go ->
// this file): TestValidBundlePassesIndependentValidator and
// the negative controls port 1:1 in shape — owner PropID
// mismatch, unresolved event, unresolved return type,
// missing graph-link dependency, unknown wire field,
// missing graph blob, unknown top-level file. Proof/identity/
// file-tamper controls are NOT ported: the new contract has
// no Proof/Identity types yet (Phase 9 backend row), and
// asserting them here would invent the surface. Parallel
// determinism becomes bag determinism (sequential validator).

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"craftland/compiler/internal/assembly"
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
	caller.Set(wire.FuncCaller_Type, wire.VarintValue(5555))
	caller.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: vvInt64(100999)})
	fn.Add(wire.FuncCaller_SubCallerData, wire.MessageValue{Msg: caller})
	files[s.mainID] = wire.WrapBlob(wire.EncodeMsg(g))

	bag := validate.Validate(validate.Options{Files: files})
	if bag.HasErrors() {
		t.Fatalf("without role profile the operand must be inert: %v", bag.Items())
	}
	bag = validate.Validate(validate.Options{
		Files: files,
		Roles: map[uint64]assembly.OperandRole{5555: {Space: assembly.SpaceProp, Position: 0}},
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
