package session_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/config"
	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/session"
	"craftland/compiler-v2/source"
	"craftland/compiler-v2/toolchain"
)

// A graph whose only imports are libraries but which witnesses dep
// items (editor enums) still gets a ScriptDepend row in stock
// manifests. Candidate previously emitted a row only for graphs
// with project imports, dropping the row (and its EnumItems) here.
func TestSessionManifestRowForEditorEnumGraph(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	toolchainDir := filepath.Join(home, ".vscode", "extensions", "craftlandstudio.ffugclanguage-1.12.0", "library", "release")
	editorPin := filepath.Join(home, "Documents", "Craftland Studio", "Projects", "PlantsVsZombiesFCC", "Temp", "UGCLanguage", "editorGen")
	if _, err := os.Stat(filepath.Join(toolchainDir, "fccompile.exe")); err != nil {
		t.Skipf("pinned toolchain not present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(editorPin, "EditorGenSymbol.json")); err != nil {
		t.Skipf("editorGen pin not present: %v", err)
	}
	assets := t.TempDir()
	src := "import \"StdLibrary.fcc\" as StdLibrary\nimport \"EditorGenLib.fcc\" as EditorGenLib\nimport Res from \"EditorGenLib.fcc\"\n\nstatic graph EditorForms {\n  func Run() string {\n    var key string = EResKeyPrefab.FxAbyssFrostBody as string\n    var p string = Res.Prefab[EResKeyPrefab.ZombieInfo] as string\n    return p + key\n  }\n}\n"
	if err := os.WriteFile(filepath.Join(assets, "Graph.fcg"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{ToolchainDir: toolchainDir, CompilerPath: filepath.Join(toolchainDir, "fccompile.exe"), Workers: 2}
	cfg.ApplyDefaults()
	mgr, err := source.Load(context.Background(), source.Options{AssetsDir: assets, EditorGenDir: editorPin, Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	gen, err := toolchain.Load(context.Background(), cfg, mgr)
	if err != nil {
		t.Fatal(err)
	}
	bundle, diags := session.Compile(context.Background(), gen, session.Options{Workers: 2})
	if len(diags) != 0 || bundle == nil {
		t.Fatalf("compile: %+v", diags)
	}
	var manifestBytes []byte
	for _, a := range bundle.Artifacts {
		if a.Path == "ScriptManifest.json" {
			manifestBytes = a.Bytes
		}
	}
	if manifestBytes == nil {
		t.Fatal("no ScriptManifest.json artifact")
	}
	var m struct {
		ScriptDepend map[string]struct {
			Scripts   []string `json:"Scripts"`
			EnumItems any      `json:"EnumItems"`
		} `json:"ScriptDepend"`
	}
	if err := json.Unmarshal(manifestBytes, &m); err != nil {
		t.Fatal(err)
	}
	wantID := emit.GraphIDFromPath("./Assets/Graph.fcg", gen.Lookup.ABI().GraphIDPrefixHex)
	row, ok := m.ScriptDepend[wantID]
	if !ok {
		t.Fatalf("ScriptDepend missing row for graph (keys=%v)", keysOf(m.ScriptDepend))
	}
	if row.EnumItems == nil || row.EnumItems == "null" {
		t.Fatalf("ScriptDepend row EnumItems = %v, want editor enum item ids", row.EnumItems)
	}
}

func keysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
