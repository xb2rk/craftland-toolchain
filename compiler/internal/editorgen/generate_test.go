package editorgen_test

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/editorgen"
	"craftland/compiler/internal/source"
)

func writeLibraryZip(t *testing.T, root, pkg string, entries map[string]string) {
	t.Helper()
	dir := filepath.Join(root, "Libraries")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, pkg+".library"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	// Deterministic entry order: manifest last is fine;
	// map iteration order does not matter for the reader.
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

// Synthetic end-to-end pin for the generator:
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
	// Special-enum settings (slice 4).
	write("EconomyMod.asset", `{"customEconomyTypes": [{"name": "Coin Gem"}], "customEconomyShops": [{"name": "Main Shop", "id": 7}]}`)
	write("WorkflowMod.asset", `{
  "children": [
    {"_tag": {"type": "ff.PhaseEntity1"}, "_entityName": "FE_0_HW_GAME_EDITOR_FLOW_START", "phaseIndex": 512, "children": []},
    {"_tag": {"type": "ff.RoundEntity1"}, "_entityName": "FE_0_HW_GAME_EDITOR_FLOW_ROUND", "phaseIndex": 1575, "children": [
      {"_tag": {"type": "ff.PhaseEntity1"}, "_entityName": "InProgress", "phaseIndex": 3964, "children": []},
      {"_tag": {"type": "ff.RoundEntity1"}, "_entityName": "NestedRound", "phaseIndex": 9, "children": []}
    ]}
  ]
}
`)
	write("EntityTagSetting.asset", `{"TagSetting": [{"label": "Boss Tag"}, {"label": "Boss Tag"}]}`)
	write("Physics.asset", `{"modOpen": true, "_layers": [{"index": 0, "name": "Default"}, {"index": 1, "name": "Water Zone"}]}`)
	write("EntityLayerSetting.asset", `{"Layer": {"0": {"id": 0, "value": "T_DEF"}, "1": {"id": 1, "value": "T_CARDS"}}}`)
	write("DataStorage.asset", `{"rankSheets": [{"sheetName": " Rank A "}], "dataSheets": [{"sheetName": "DataB"}, {"sheetName": "Rank A"}]}`)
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

@ScriptName=Float
@ModuleLib=StdLibrary
type Float : Object = 4 {
}

@ScriptName=String
@ModuleLib=StdLibrary
type String : Object = 5 {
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

@ScriptName=AnimationControllerID
type AnimationCtrlID : Object = 295 {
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
    "ac": {"id": "ac", "children": [
      {"refer": {"fileId": "acfile1", "filePath": "Assets\\Animators\\PlayerAC.ac", "fileType": "ac"}, "scriptName": "PlayerAC", "children": []}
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
	writeFile("Assets/Animators/PlayerAC.ac", `{"_tag": {"type": "ACEntity"}, "_entityId": "acroot", "children": [{"_entityName": "Idle", "children": []}, {"_entityName": "Run", "children": []}]}`)
	writeFile("Cache/Atlas/a-testatlas1/atlas.json", `{"spriteInfos": [{"autoname": "Sp1", "fileId": "texfile1"}]}`)
	writeFile("stockcfg/csv/sound/WorkshopAudio.csv", "Id,SoundType,SoundTypeKey,SoundId,ResourceId,SoundKey,CraftlandShowControl,FEShowControl,IsObsolote,ResourceLevel\n1,3,x,1,SOUND_SFX_UI_EnterFail,T_39_HJ_WS_SOUND13,,,,\n")
	// Package additional description (GenerateFromECAD):
	// the editor unzips it from the .library root into
	// Cache/<pkg>/description.ecad and loads it on top of
	// the builtin description.
	writeFile("Cache/testpkg/description.ecad", `
@ScriptName=Mode
@ModuleLib=testpkg
enum PkgMode : Int = 700001 {
    Calm = 1
    Excited = 2
}

@ScriptName=Vec3
@ModuleLib=testpkg
type PkgVec : Tuple = 700002 {
    X : Int
    Y : Float
}

@ScriptName=PkgWidget
@ModuleLib=testpkg
type PkgWidgetComp : Component = 700003 {
    Title : String
    Count : Int
}

@ScriptName=PkgPing
event PkgPingEvent {
    amount : Int
}

@ScriptName=BaseComp
partial BaseComp : Component {
    Extra : Int
}
`)
	writeFile("stockcfg/loc/FE/fe_loc-en.json", `{"FE_0_HW_GAME_EDITOR_FLOW_START": "Start", "FE_0_HW_GAME_EDITOR_FLOW_ROUND": "Rounds"}`)
	writeFile("stockcfg/loc/FF/en.json", `{"T_DEF": "Default", "T_CARDS": "Cards"}`)
	// Per-package library (slice 4): a zip with manifest +
	// one ECAD logic graph.
	writeLibraryZip(t, root, "testpkg", map[string]string{
		"manifest.json": `{"UUID": "testpkg", "Children": [{"Name": "Logic.eca", "UUID": "file99", "Type": "eca"}]}`,
		"files/Assets/Logic.eca": `{
  "variables": [{"id": "v9", "name": "Count", "type": "Int", "value": null}],
  "graphData": {"ownerType": "Entity", "componentTypes": "Entity", "isStatic": false, "platform": 2},
  "blocks": {"blocks": []}
}`,
	})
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
		"[platform_server]\n[platform_client]\ndeclare static graph Res {\n    Prefab Map<EResKeyPrefab, PrefabID>\n    Sprite Map<EResKeySprite, SpriteID>\n    Sound Map<EResKeySound, AudioID>\n    CSV Map<EResKeyCSV, CsvID>\n    AnimationController Map<EResKeyAnimationController, AnimationControllerID>\n    Scene Map<EResKeyScene, string>\n    UI Map<EResKeyUI, CustomUIAssetID>\n    Main Map<EResKeyMain, entity>\n    Hud Map<EResKeyHud, CustomUIWidgetID>\n}",
		// Special enum sections (slice 4).
		"partial enum Economy.MoneyType {\n    // Coin Gem\n    __Coin6Gem__ = 2\n\n}",
		"[element entity]\nenum ECustomShop {\n    // Main Shop\n    __Main6Shop__\n\n}",
		"enum ETag {\n    // Boss Tag\n    __Boss6Tag__ = \"Boss Tag\"\n\n    // Boss Tag\n    __Boss6Tag___1 = \"Boss Tag\"\n\n}",
		"enum EPhase {\n    // Start\n    Start = 512\n\n    // Rounds\n    Rounds = 1575\n\n    // Rounds / InProgress\n    InProgress = 3964\n\n}",
		"enum EPhysicalLayer {\n    // 0:Default\n    Default = 0\n\n    // 1:Water Zone\n    __Water6Zone__ = 1\n\n}",
		"enum EVisibilityLayer {\n    // 0:Default\n    Default = 0\n\n    // 1:Cards\n    Cards = 1\n\n}",
		"enum EDataTable {\n    // Rank A\n    __Rank6A__ = \"Rank A\"\n\n    // DataB\n    DataB = \"DataB\"\n\n}",
		// Animation-controller resource + ACState section.
		"[element AnimationControllerID]\nenum EResAnimationController {\n    PlayerAC\n}",
		"AnimationController Map<EResKeyAnimationController, AnimationControllerID>",
		"// PlayerAC\nenum EACStatePlayerAC {\n    // Idle\n    Idle = \"Idle\"\n\n    // Run\n    Run = \"Run\"\n\n}",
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
		// Special enum symbols (IDs from the probing
		// simulation: tuple took 100001, specials follow).
		`"Name": "EPhase"`, `"ID": 100002`,
		`"Name": "ECustomShop"`, fmt.Sprintf(`"ID": %d`, dialect.IDFloor),
		`"Name": "__Main6Shop__"`, `"Value": 7`,
		`"Name": "ETag"`, `"ID": 100003`,
		`"Name": "EPhysicalLayer"`, `"ID": 100004`,
		`"Name": "EVisibilityLayer"`, `"ID": 100005`,
		`"Name": "EDataTable"`, `"ID": 100006`,
		`"Name": "EResAnimationController"`, `"Value": "AbCdEfGh.acfile1"`,
		`"Name": "EACStatePlayerAC"`, `"ID": 100007`,
		`"Name": "Idle"`, `"Value": "Idle"`,
		// Per-package FileSpace + graph.
		`"Path": "testpkg.fcc"`, `"ID": "testpkg.file99"`,
		// GenerateFromECAD symbols.
		`"Name": "Mode"`, `"ID": 700001`,
		`"Name": "Vec3"`, `"ID": 700002`,
		`"Name": "PkgWidget"`, `"ID": 700003`,
		`"Name": "PkgPing"`, `"Name": "BaseComp"`, `"Name": "Extra"`,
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
	// Per-package file: TODO enum placeholder, package
	// ECAD graph, and the same special sections; the root
	// file must not contain the package graph.
	pkgContent, ok := res.Files["testpkg.fcc"]
	if !ok {
		t.Fatalf("missing package file testpkg.fcc (files=%v)", res.Files)
	}
	for _, want := range []string{
		"//TODO: export resources enum in package",
		"// testpkg://Logic.eca\n[platform_server]\ndeclare graph ",
		"    // Count\n    Count int",
		"enum ETag {",
		"import \"Economy.fcc\" as Economy",
		// GenerateFromECAD sections (package description).
		"// PkgMode, type: Int\nenum Mode {\n    // Calm\n    Calm = 1\n\n    // Excited\n    Excited = 2\n\n}",
		"tuple Vec3 {\n    // X\n    X int\n\n    // Y\n    Y float\n\n}",
		"component PkgWidget {\n    // Title\n    Title string\n\n    // Count\n    Count int\n\n}",
		"partial component BaseComp {\n    // Extra\n    Extra int\n\n}",
		"// PkgPing(amount Int)\n[platform_server]\n[platform_client]\nevent PkgPing( _amount int)",
	} {
		if !strings.Contains(pkgContent, want) {
			t.Errorf("package file missing %q\n---\n%s", want, pkgContent)
		}
	}
	if strings.Contains(pkgContent, "enum EResPrefab") || strings.Contains(pkgContent, "declare static graph Res") {
		t.Errorf("package file must not contain resource sections:\n%s", pkgContent)
	}
	if strings.Contains(res.HeaderFile, "testpkg://Logic.eca") {
		t.Errorf("root file must not contain package graph:\n%s", res.HeaderFile)
	}
	// Sanity: source files param optional (nil) works.
	_ = source.File{}
}

// TestEmbeddedStockAssetsPinned guards the vendored
// embedded copies against accidental drift: every file in
// assets/sha256sums.txt must hash to its pinned value.
func TestEmbeddedStockAssetsPinned(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("assets", "sha256sums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("bad sha256sums line %q", line)
		}
		seen[fields[1]] = true
		content, err := os.ReadFile(filepath.Join("assets", fields[1]))
		if err != nil {
			t.Fatalf("pinned file %s: %v", fields[1], err)
		}
		sum := sha256.Sum256(content)
		if got := hex.EncodeToString(sum[:]); got != fields[0] {
			t.Errorf("%s hash drift: got %s want %s", fields[1], got, fields[0])
		}
	}
	for _, name := range []string{"description.ecad", "WorkshopAudio.csv", "fe_loc-en.json", "ff-en.json"} {
		if !seen[name] {
			t.Errorf("embedded %s missing from sha256sums.txt", name)
		}
	}
}

// TestGenerateEmbeddedDescription: with no -description
// path, Generate falls back to the vendored embedded
// stock description (the headless default for projects
// without a Studio install).
func TestGenerateEmbeddedDescription(t *testing.T) {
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
	write("ECATypeSetting.asset", `{"TypeDefines": {"Custom1": {"label": "My Comp", "name": "Custom1", "bases": ["Component"], "typeID": 100050, "PropDefines": [{"propID": 100051, "name": "PROP_1", "label": "Hp", "type": "Int"}]}}}`)
	write("ECAEnumSetting.asset", `{"enumDefines": {"CustomEnum1": {"label": "Mood", "key": "CustomEnum1", "type": "Int", "typeID": 100060, "info": [{"label": "Calm", "key": "E1", "value": 3, "type": "Int"}]}}}`)
	write("ECAEventSetting.asset", `{"customEventDefines": {}}`)
	write("ECATupleSetting.asset", `{"tupleDefines": {}}`)
	write("ECAAliasSetting.asset", `{"aliasDefines": {}}`)
	if err := os.WriteFile(filepath.Join(root, "main.gproj"), []byte(`{"nsId":"AbCdEfGh"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// No description file anywhere; StockConfig/StockLib
	// empty: embedded stock assets must carry generation.
	res, err := editorgen.Generate(editorgen.Options{ProjectRoot: root})
	if err != nil {
		t.Fatalf("generate with embedded description: %v", err)
	}
	if !strings.Contains(res.HeaderFile, "enum Mood") {
		t.Errorf("header missing enum Mood:\n%s", res.HeaderFile)
	}
	if !strings.Contains(res.SymbolJSON, `"Name": "Mood"`) {
		t.Errorf("symbol missing Mood:\n%s", res.SymbolJSON)
	}
}
