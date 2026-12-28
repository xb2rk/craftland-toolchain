package parity_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/parity"
	"craftland/compiler/internal/wire"
)

// bundleWithIDs builds a one-assembly + one-graph bundle
// whose allocated IDs are the given base offsets. Two bundles
// built with different offsets must compare equal: alpha-
// renaming through each side's own assembly declarations is
// the whole contract.
func bundleWithIDs(t *testing.T, base uint64, graphIDPrefix string) map[string][]byte {
	t.Helper()
	typeID, propID, eventID := base+1, base+201, base+301
	ty := wire.NewMsg(wire.MsgUgcType)
	ty.Set(wire.UgcType_ID, wire.VarintValue(typeID))
	ty.Set(wire.UgcType_Name, wire.StringValue("Comp"))
	prop := wire.NewMsg(wire.MsgTypeProp)
	prop.Set(wire.TypeProp_ID, wire.VarintValue(propID))
	prop.Set(wire.TypeProp_Name, wire.StringValue("Hp"))
	comp := wire.NewMsg(wire.MsgTypeComp)
	comp.Set(wire.TypeComp_ID, wire.VarintValue(typeID))
	comp.Set(wire.TypeComp_Props, wire.PackedValue{propID})
	tree := wire.NewMsg(wire.MsgTypeTree)
	tree.Add(wire.TypeTree_TypeMap, wire.MessageValue{Msg: ty})
	tree.Add(wire.TypeTree_CmpProps, wire.MessageValue{Msg: prop})
	tree.Add(wire.TypeTree_Components, wire.MessageValue{Msg: comp})
	ev := wire.NewMsg(wire.MsgCustomEvent)
	ev.Set(wire.CustomEvent_ID, wire.VarintValue(eventID))
	ev.Set(wire.CustomEvent_Name, wire.StringValue("MyEvent"))
	asm := wire.NewMsg(wire.MsgAssembly)
	asm.Set(wire.Assembly_OriginalScriptPath, wire.StringValue("./Assets/Comp.fcc"))
	asm.Add(wire.Assembly_CustomTypeMap, wire.MessageValue{Msg: tree})
	asm.Add(wire.Assembly_CustomEventData, wire.MessageValue{Msg: ev})

	gid, err := assembly.BlobID(nil, "Main.fcg")
	if err != nil {
		t.Fatal(err)
	}
	varDef := wire.NewMsg(wire.MsgVarDef)
	varDef.Set(wire.VarDef_ID, wire.StringValue("v1"))
	varDef.Set(wire.VarDef_Name, wire.StringValue("thing"))
	varDef.Set(wire.VarDef_TypeID, wire.VarintValue(typeID))
	rule := wire.NewMsg(wire.MsgRule)
	rule.Set(wire.Rule_EventType, wire.VarintValue(eventID))
	g := wire.NewMsg(wire.MsgGraph)
	g.Set(wire.Graph_ID, wire.StringValue(gid))
	g.Set(wire.Graph_Name, wire.StringValue("Main"))
	g.Add(wire.Graph_Variables, wire.MessageValue{Msg: varDef})
	g.Add(wire.Graph_Rules, wire.MessageValue{Msg: rule})

	manifest := map[string]any{
		"ScriptDepend": map[string]any{gid: map[string]any{
			"Scripts":          []any{},
			"ComponentItems":   []any{float64(typeID)},
			"PartialPropItems": map[string]any{fmt.Sprint(typeID): []any{float64(propID)}},
			"EnumItems":        []any{},
			"EventItems":       []any{float64(eventID)},
		}},
		"ModuleDepend":        []any{},
		"ForceExportScripts":  map[string]any{},
		"GraphID2Path":        map[string]any{gid: "./Assets/Main.fcg"},
		"ElementEnumValueIDs": map[string]any{},
	}
	manData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	compKey, err := assembly.BlobID(nil, "Comp.fcc")
	if err != nil {
		t.Fatal(err)
	}
	_ = graphIDPrefix
	return map[string][]byte{
		assembly.ScriptManifestFileName: manData,
		compKey + ".fccb":               wire.WrapBlob(wire.EncodeMsg(asm)),
		gid:                             wire.WrapBlob(wire.EncodeMsg(g)),
	}
}

func TestAlphaRenamingEqualAcrossAllocations(t *testing.T) {
	stock := bundleWithIDs(t, dialect.IDFloor, "")
	cand := bundleWithIDs(t, dialect.IDFloor*5, "")
	rep := parity.Compare(stock, cand, nil)
	if !rep.Equal() {
		t.Fatalf("alpha-renamed bundles must compare equal:\n%s", rep.Summary())
	}
}

func TestComparatorReportsRealDiffs(t *testing.T) {
	stock := bundleWithIDs(t, dialect.IDFloor, "")
	cand := bundleWithIDs(t, dialect.IDFloor*5, "")
	// Rename the graph variable on the candidate side only.
	gid, _ := assembly.BlobID(nil, "Main.fcg")
	g := wire.DecodeMsg(wire.UnwrapBlob(cand[gid]), wire.MsgGraph)
	vd := g.GetMessages(wire.Graph_Variables)[0]
	vd.Set(wire.VarDef_Name, wire.StringValue("renamed"))
	cand[gid] = wire.WrapBlob(wire.EncodeMsg(g))
	rep := parity.Compare(stock, cand, nil)
	if rep.Equal() || len(rep.GraphDiffs) == 0 {
		t.Fatalf("renamed variable must diff, got: %s", rep.Summary())
	}
	// Inventory asymmetry.
	cand["extra.fcg"] = cand[gid]
	rep = parity.Compare(stock, cand, nil)
	if len(rep.MissingStock) == 0 {
		t.Fatalf("extra candidate file must be reported, got: %s", rep.Summary())
	}
	// Manifest asymmetry.
	cand2 := bundleWithIDs(t, dialect.IDFloor, "")
	delete(cand2, assembly.ScriptManifestFileName)
	rep = parity.Compare(stock, cand2, nil)
	if rep.Equal() {
		t.Fatalf("missing manifest must diff: %s", rep.Summary())
	}
}

// TestStockOracleSelfCompare canonicalizes the frozen stock
// outputs in lab/stock-oracle/expected (temp absolute paths
// embedded in blob names are invisible to the comparator,
// which pairs by manifest path). S005 must expose the
// BitwiseNot opcode; S008 the BitwiseCommon selector shape.
func TestStockOracleSelfCompare(t *testing.T) {
	for _, tc := range []struct{ dir, want string }{
		{"S005_unary", "BitwiseNot"},
		{"S008_bitwise", "BitwiseCommon"},
	} {
		outDir := filepath.Join("..", "..", "..", "lab", "stock-oracle", "expected", tc.dir, "out")
		entries, err := os.ReadDir(outDir)
		if err != nil {
			t.Skipf("stock oracle %s unavailable: %v", tc.dir, err)
		}
		files := map[string][]byte{}
		for _, e := range entries {
			data, err := os.ReadFile(filepath.Join(outDir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			files[e.Name()] = data
		}
		rep := parity.Compare(files, files, nil)
		if !rep.Equal() {
			t.Fatalf("%s self-compare must be equal: %s", tc.dir, rep.Summary())
		}
		bindings := parity.BindingsOf(files, nil)
		found := false
		for name, data := range files {
			if strings.HasSuffix(name, ".fccb") || name == assembly.ScriptManifestFileName {
				continue
			}
			m := wire.DecodeMsg(wire.UnwrapBlob(data), wire.MsgGraph)
			if strings.Contains(parity.CanonicalMsg(m, bindings), tc.want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s canonical graph does not contain %q", tc.dir, tc.want)
		}
	}
}
