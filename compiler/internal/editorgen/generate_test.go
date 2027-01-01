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
`
	if err := os.WriteFile(descPath, []byte(desc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.gproj"), []byte(`{"nsId":"AbCdEfGh"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := editorgen.Generate(editorgen.Options{ProjectRoot: root, Description: descPath})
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
	} {
		if !strings.Contains(res.SymbolJSON, want) {
			t.Errorf("symbol json missing %q\n---\n%s", want, res.SymbolJSON)
		}
	}
	// Sanity: source files param optional (nil) works.
	_ = source.File{}
}
