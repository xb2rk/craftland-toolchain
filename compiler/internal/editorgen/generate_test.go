package editorgen_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/editorgen"
	"craftland/compiler/internal/source"
)

// Synthetic end-to-end pin for the slice-1 generator:
// a minimal project (one custom component, enum, event,
// tuple + label override) generates the expected sections
// and symbol entries. The 7-project field diff lives in
// diff_test.go (env-gated).
func TestGenerateSyntheticProject(t *testing.T) {
	root := t.TempDir()
	ps := filepath.Join(root, "ProjectSettings")
	if err := os.MkdirAll(ps, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(ps, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ECATypeSetting.asset", `{
  "_tag": {"type": "ecaDesc"},
  "TypeDefines": {
    "Custom1": {"label": "My Comp", "name": "Custom1", "bases": ["Component"], "typeID": 100050,
      "PropDefines": [{"propID": 100051, "name": "PROP_1", "label": "Hp", "type": "Int"}]}
  }
}
//"{FE:{"v":"1.20.1","c":{"FF":5001},"s":100}
`)
	write("ECAEnumSetting.asset", `{
  "enumDefines": {
    "CustomEnum1": {"label": "Mood", "key": "CustomEnum1", "type": "Int", "typeID": 100060,
      "info": [{"label": "Calm One", "key": "E1", "value": 3, "type": "Int"}]}
  }
}
`)
	write("ECAEventSetting.asset", `{
  "customEventDefines": {
    "signal_1": {"name": "OnPing", "enitityType": "Component", "typeID": 100070,
      "props": [{"name": "amount", "value": "Int", "key": 1}], "apiTargetV2": "both", "key": "signal_1"}
  }
}
`)
	write("ECATupleSetting.asset", `{
  "tupleDefines": {
    "Vec": {"label": "Vec", "name": "Vec", "info": [{"label": "X", "name": "X", "type": "Int", "index": 0}]}
  }
}
`)
	write("ECAAliasSetting.asset", `{"aliasDefines": {}}
`)
	write("EditorGenSymbolSetting.asset", `{
  "GenSymbol": {
    "Components": {"Custom1": {"label": "Renamed", "props": {}}},
    "Events": {}, "Graphs": {}, "Enums": {}, "Tuples": {}, "Aliases": {}
  }
}
`)
	descPath := filepath.Join(root, "description.ecad")
	desc := `
@ScriptName=Component
@ModuleLib=StdLibrary
type Component : Object = 164 {
}

@ScriptName=Int
@ModuleLib=StdLibrary
type Int : Object = 3 {
}

type PrefabID : Object = 289 {
}

type SpriteID : Object = 290 {
}

type AudioID : Object = 291 {
}

type CsvID : Object = 292 {
}

@ScriptName=CustomUIAssetID
type CustomHudAssetID : Object = 293 {
}

@ScriptName=CustomUIWidgetID
type CustomHudWidgetID : Object = 294 {
}
`
	if err := os.WriteFile(descPath, []byte(desc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.gproj"), []byte(`{"nsId":"AbCdEfGh"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// ECAD logic graph: variables + one fna function.
	ecaDir := filepath.Join(root, "Assets", "ECA")
	if err := os.MkdirAll(ecaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	eca := `{
  "variables": [{"id": "v1", "name": "Count", "type": "Int", "value": null}],
  "graphData": {"ownerType": "Entity", "componentTypes": "Entity", "isStatic": true, "platform": 1},
  "blocks": {"blocks": [
    {"type": "fna", "id": "b1", "fields": {"N": "GetCount"}, "extraState": [{"id": "_a1", "name": "scale", "type": "Int", "isOut": true}]}
  ]}
}
`
	if err := os.WriteFile(filepath.Join(ecaDir, "Demo.eca"), []byte(eca), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ecaDir, "Demo.eca.meta"), []byte(`{"fileId":"file123"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Resource registration (slice 3): one prefab, a lib +
	// atlas-packed sprite, a lib sound, a csv, a scene with
	// one entity and a ui with one widget.
	write("ResourceRegisteration.asset", `{
  "_tag": {"type": "ResourceRegisteration"},
  "Resource": {
    "prefab": {"id": "prefab", "children": [
      {"refer": {"fileId": "prefabfile1", "filePath": "Assets\\Prefabs\\Box.prefab", "fileType": "prefab"}, "scriptName": "Box", "children": []}
    ]},
    "texture": {"id": "texture", "children": [
      {"refer": {"fileId": "libhash1", "filePath": "lib://fftextures/Icons/ICO_BOX.png", "fileType": "texture"}, "scriptName": "BoxIcon", "children": []},
      {"refer": {"fileId": "texfile1", "filePath": "Assets\\Art\\Local.png", "fileType": "texture"}, "scriptName": "LocalIcon", "children": []}
    ]},
    "sound": {"id": "sound", "children": [
      {"refer": {"fileId": "libhash2", "filePath": "lib://ffsounds/WorkshopAudio/T_39_HJ_WS_SOUND13.wav", "fileType": "sound"}, "scriptName": "Fail", "children": []}
    ]},
    "csv": {"id": "csv", "children": [
      {"refer": {"fileId": "csvfile1", "filePath": "Assets\\CSV\\Data.csv", "fileType": "csv"}, "scriptName": "Data", "children": []}
    ]},
    "scene": {"id": "scene", "children": [
      {"refer": {"fileId": "scenefile1", "filePath": "Assets\\Scene\\Main.scene", "fileType": "scene"}, "scriptName": "Main", "children": [{"id": "ent1", "scriptName": "Root"}]}
    ]},
    "ui": {"id": "ui", "children": [
      {"refer": {"fileId": "uifile1", "filePath": "Assets\\UI\\Hud.ui", "fileType": "ui"}, "scriptName": "Hud", "children": [{"id": "w1", "scriptName": "Panel"}]}
    ]}
  },
  "children": []
}
`)
	writeFile := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("Assets/Prefabs/Box.prefab", `{"_tag": {"type": "Prefab"}, "_entityId": "root1", "children": [{"_entityId": "childEnt", "children": []}]}`)
	writeFile("Assets/Art/Local.png", "png")
	writeFile("Assets/Art/Local.png.meta", `{"fileId": "texfile1"}`)
	writeFile("Assets/UI/Hud.ui", `{"_tag": {"type": "UIRootEntity"}, "_entityId": "hudRoot", "children": []}`)
	writeFile("Assets/CSV/Data.csv", "a,b\n1,2\n")
	writeFile("Assets/Scene/Main.scene", `{"_tag": {"type": "Scene"}, "_entityId": "sceneRoot", "children": []}`)
	writeFile("Cache/Atlas/a-testatlas1/atlas.json", `{"spriteInfos": [{"autoname": "Sp1", "fileId": "texfile1"}]}`)
	writeFile("stockcfg/csv/sound/WorkshopAudio.csv", "Id,SoundType,SoundTypeKey,SoundId,ResourceId,SoundKey,CraftlandShowControl,FEShowControl,IsObsolote,ResourceLevel\n1,3,x,1,SOUND_SFX_UI_EnterFail,T_39_HJ_WS_SOUND13,,,,\n")
	res, err := editorgen.Generate(editorgen.Options{
		ProjectRoot: root,
		Description: descPath,
		StockConfig: filepath.Join(root, "stockcfg"),
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, want := range []string{
		"component Renamed {",
		"Hp int",
		"enum Mood {",
		// pb.o maps the space to base62 '6' and wraps the
		// changed result in double underscores.
		"__Calm6One__ = 3",
		"event OnPing( amount int)",
		"tuple Vec {",
		// ECAD declare graph from the .eca fixture.
		"// Assets\\ECA\\Demo.eca\n[platform_client]\ndeclare static graph __AssetsA3ECAA3Demoneca__ {",
		"    // Count\n    Count int",
		"    // GetCount(out var scale Int)\n    func GetCount( out var scale int) ",
		// Resource static enums (asset order, element type
		// from the description) + scene/ui details.
		"[element PrefabID]\nenum EResPrefab {\n    Box\n}",
		"[element SpriteID]\nenum EResSprite {\n    BoxIcon\n    LocalIcon\n}",
		"[element AudioID]\nenum EResSound {\n    Fail\n}",
		"[element CsvID]\nenum EResCSV {\n    Data\n}",
		"[element string]\nenum EResScene {\n    Main\n}",
		"[element CustomUIAssetID]\nenum EResUI {\n    Hud\n}",
		"[element entity]\nenum EResSceneMain {\n    Root\n}",
		"[element CustomUIWidgetID]\nenum EResUIHud {\n    Panel\n}",
		// Resource key enums.
		"enum EResKeyPrefab {\n    Box = \"Box\"\n}",
		"enum EResKeyMain {\n    Root = \"Root\"\n}",
		// Res graph declaration (asset order groups, then
		// scene/ui details with nested children).
		"[platform_server]\n[platform_client]\ndeclare static graph Res {\n    Prefab Map<EResKeyPrefab, PrefabID>\n    Sprite Map<EResKeySprite, SpriteID>\n    Sound Map<EResKeySound, AudioID>\n    CSV Map<EResKeyCSV, CsvID>\n    Scene Map<EResKeyScene, string>\n    UI Map<EResKeyUI, CustomUIAssetID>\n    Main Map<EResKeyMain, entity>\n    Hud Map<EResKeyHud, CustomUIWidgetID>\n}",
	} {
		if !strings.Contains(res.HeaderFile, want) {
			t.Errorf("header missing %q\n---\n%s", want, res.HeaderFile)
		}
	}
	// Label override wins over sanitized label for the component.
	if strings.Contains(res.HeaderFile, "component My6Comp") || strings.Contains(res.HeaderFile, "component My Comp") {
		t.Errorf("component name should use the label override:\n%s", res.HeaderFile)
	}
	for _, want := range []string{
		`"Name": "Renamed"`, `"Name": "Mood"`, `"Name": "OnPing"`, `"Name": "Vec"`,
		`"UIDSeed": 100071`, `"Name": "AbCdEfGh"`,
		`"ID": "AbCdEfGh.file123"`, `"Name": "__AssetsA3ECAA3Demoneca__"`,
		`"ID": "v1"`, `"ID": "GetCount"`,
		// Resource symbol entries: prefab/scene/ui global
		// indices follow encounter order (prefabs, scenes,
		// UIs); lib sprite = file stem, atlas sprite from
		// the Cache/Atlas fixture, lib sound from the csv.
		`"Name": "EResPrefab"`, `"Value": "/1/childEnt"`,
		`"Name": "BoxIcon"`, `"Value": "ICO_BOX"`,
		`"Name": "LocalIcon"`, `"Value": "AbCdEfGh.a-testatlas1/Sp1"`,
		`"Name": "Fail"`, `"Value": "SOUND_SFX_UI_EnterFail"`,
		`"Name": "Data"`, `"Value": "AbCdEfGh.csvfile1"`,
		`"Name": "EResScene"`, `"Value": "AbCdEfGh.scenefile1"`,
		`"Name": "Hud"`, `"Value": "/3/hudRoot"`,
		`"Name": "Root"`, `"Value": "/2/ent1"`,
		`"Name": "Panel"`, `"Value": 1`,
		`"Name": "EResKeyPrefab"`,
		`"ID": "EDITOR_GEN_Resourceprefab"`, `"Name": "Prefab"`,
		`"ID": "Editor_Gen_Resource_Scene_Main"`,
		`"ID": "Editor_Gen_Resource_UI_Hud"`,
		`"ID": "EDITOR_GEN_RESOURCE_REGISTERATION_ID`,
	} {
		if !strings.Contains(res.SymbolJSON, want) {
			t.Errorf("symbol json missing %q\n---\n%s", want, res.SymbolJSON)
		}
	}
	// Section order: custom enums, then resource static+key
	// enums (inside the enum section); ECAD graphs, then the
	// Res graph (inside the graph section).
	moodIdx := strings.Index(res.HeaderFile, "enum Mood")
	resEnumIdx := strings.Index(res.HeaderFile, "enum EResPrefab")
	keyIdx := strings.Index(res.HeaderFile, "enum EResKeyPrefab")
	ecadIdx := strings.Index(res.HeaderFile, "graph __AssetsA3ECAA3Demoneca__")
	resGraphIdx := strings.Index(res.HeaderFile, "graph Res {")
	if !(moodIdx >= 0 && moodIdx < resEnumIdx && resEnumIdx < keyIdx) {
		t.Errorf("resource enums misplaced: mood=%d res=%d key=%d\n%s", moodIdx, resEnumIdx, keyIdx, res.HeaderFile)
	}
	if !(ecadIdx >= 0 && ecadIdx < resGraphIdx) {
		t.Errorf("Res graph misplaced: ecad=%d res=%d\n%s", ecadIdx, resGraphIdx, res.HeaderFile)
	}
	// Sanity: source files param optional (nil) works.
	_ = source.File{}
}
