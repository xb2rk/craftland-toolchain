package assembly

import (
	"encoding/json"
	"testing"
)

func TestGraphID_S002Stock(t *testing.T) {
	// Stock-observed blob name for display path ./Assets/Graph.fcg with S002 prefix.
	prefix := []byte{0xbb, 0xad, 0x73, 0xe0, 0x5c, 0x3d}
	got := GraphID("./Assets/Graph.fcg", prefix)
	want := "u61z4Fw9Li9Bc3NldHMvR3JhcGguZmNn"
	if got != want {
		t.Fatalf("GraphID=%q want %q", got, want)
	}
}

func TestBuildManifest_S002Shape(t *testing.T) {
	prefix := []byte{0xbb, 0xad, 0x73, 0xe0, 0x5c, 0x3d}
	b, err := BuildManifest(ManifestInput{
		GraphDisplayPaths: []string{"./Assets/Graph.fcg"},
		Rows:              map[string]DepRow{"./Assets/Graph.fcg": {}},
		Modules:           []string{"StdLibrary"},
		Prefix:            prefix,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(b) == 0 || b[len(b)-1] == '\n' {
		t.Fatalf("manifest must not end with newline")
	}
	var m ScriptManifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, b)
	}
	if len(m.ModuleDepend) != 1 || m.ModuleDepend[0] != "StdLibrary" {
		t.Fatalf("ModuleDepend=%v", m.ModuleDepend)
	}
	if len(m.ScriptDepend) != 0 {
		t.Fatalf("ScriptDepend should be empty, got %#v", m.ScriptDepend)
	}
	id := GraphID("./Assets/Graph.fcg", prefix)
	if m.GraphID2Path[id] != "./Assets/Graph.fcg" {
		t.Fatalf("GraphID2Path=%v", m.GraphID2Path)
	}
	if m.ForceExportScripts == nil || m.ElementEnumValueIDs == nil {
		t.Fatalf("nil required maps")
	}
}

func TestBuildManifest_NonEmptyRow(t *testing.T) {
	prefix := []byte{1, 2, 3}
	b, err := BuildManifest(ManifestInput{
		GraphDisplayPaths: []string{"./Assets/A.fcg"},
		Rows: map[string]DepRow{
			"./Assets/A.fcg": {Events: []uint64{55, 12}, Components: []uint64{9}, Enums: []uint64{7}, Partial: map[uint64][]uint64{9: {2, 1}}},
		},
		Prefix: prefix,
	})
	if err != nil {
		t.Fatal(err)
	}
	var m ScriptManifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	id := GraphID("./Assets/A.fcg", prefix)
	row, ok := m.ScriptDepend[id]
	if !ok {
		t.Fatalf("missing row for %s: %+v", id, m.ScriptDepend)
	}
	var gotComps, gotEnums, gotEvents, gotPartial []uint64
	if err := json.Unmarshal(row.ComponentItems, &gotComps); err != nil || len(gotComps) != 1 || gotComps[0] != 9 {
		t.Fatalf("ComponentItems=%s err=%v", row.ComponentItems, err)
	}
	if err := json.Unmarshal(row.EnumItems, &gotEnums); err != nil || len(gotEnums) != 1 || gotEnums[0] != 7 {
		t.Fatalf("EnumItems=%s err=%v", row.EnumItems, err)
	}
	if err := json.Unmarshal(row.EventItems, &gotEvents); err != nil || len(gotEvents) != 2 || gotEvents[0] != 12 || gotEvents[1] != 55 {
		t.Fatalf("EventItems=%s err=%v", row.EventItems, err)
	}
	if err := json.Unmarshal(row.PartialPropItems["9"], &gotPartial); err != nil || len(gotPartial) != 2 || gotPartial[0] != 1 || gotPartial[1] != 2 {
		t.Fatalf("PartialPropItems=%v err=%v", row.PartialPropItems, err)
	}
}

func TestBuildManifest_ElementEnumValues_PreserveTypedValues(t *testing.T) {
	prefix := []byte{1, 2, 3}
	b, err := BuildManifest(ManifestInput{
		GraphDisplayPaths: []string{"./Assets/A.fcg"},
		Rows:              map[string]DepRow{},
		Prefix:            prefix,
		ElementEnumValues: map[string][]any{"1001": {int64(7), "hello"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var m ScriptManifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var got []any
	if err := json.Unmarshal(m.ElementEnumValueIDs["1001"], &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len=%d got=%v", len(got), got)
	}
	// JSON numbers decode as float64 in interface{}; value must be numeric 7, not string "7".
	n, ok := got[0].(float64)
	if !ok || n != 7 {
		t.Fatalf("value[0] type/value=%T %v", got[0], got[0])
	}
	s, ok := got[1].(string)
	if !ok || s != "hello" {
		t.Fatalf("value[1] type/value=%T %v", got[1], got[1])
	}
}
