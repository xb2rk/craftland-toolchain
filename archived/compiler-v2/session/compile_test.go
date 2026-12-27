package session_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"craftland/compiler-v2/config"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/session"
	"craftland/compiler-v2/source"
	"craftland/compiler-v2/toolchain"
)

func TestSessionMiniFixtureDeterministicAndProof(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	toolchainDir := filepath.Join(home, ".vscode", "extensions", "craftlandstudio.ffugclanguage-1.12.0", "library", "release")
	assets := filepath.Join(root, "compiler", "testdata", "fixtures", "mini", "Assets")
	cfg := config.Config{ToolchainDir: toolchainDir, CompilerPath: filepath.Join(toolchainDir, "fccompile.exe"), Workers: 2}
	cfg.ApplyDefaults()
	mgr, err := source.Load(context.Background(), source.Options{AssetsDir: assets, Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	gen, err := toolchain.Load(context.Background(), cfg, mgr)
	if err != nil {
		t.Fatal(err)
	}
	fixed := map[string]uint64{"Widget": 100531}
	b1, diags := session.Compile(context.Background(), gen, session.Options{Workers: 2, FixedTypes: fixed})
	if len(diags) != 0 || b1 == nil {
		t.Fatalf("compile: %+v", diags)
	}
	b2, diags := session.Compile(context.Background(), gen, session.Options{Workers: 4, FixedTypes: fixed})
	if len(diags) != 0 || b2 == nil || len(b1.Artifacts) != len(b2.Artifacts) {
		t.Fatalf("determinism failed: %+v", diags)
	}
	for i := range b1.Artifacts {
		if b1.Artifacts[i].Path != b2.Artifacts[i].Path || string(b1.Artifacts[i].Bytes) != string(b2.Artifacts[i].Bytes) {
			t.Fatalf("artifact %d differs across worker counts", i)
		}
	}
	if err := contract.VerifyProof(b1.Proof, b1.Artifacts); err != nil {
		t.Fatal(err)
	}
	// Manifest parity with stock mini.ScriptManifest.json GraphID2Path.
	wantBytes, err := os.ReadFile(filepath.Join(home, "AppData", "Local", "Temp", "opencode", "stock-fixtures", "mini.stock.ScriptManifest.json"))
	if err != nil {
		t.Skip(err)
	}
	var want struct {
		GraphID2Path map[string]string `json:"GraphID2Path"`
		ModuleDepend []string          `json:"ModuleDepend"`
	}
	if err := json.Unmarshal(wantBytes, &want); err != nil {
		t.Fatal(err)
	}
	var got struct {
		GraphID2Path map[string]string `json:"GraphID2Path"`
		ModuleDepend []string          `json:"ModuleDepend"`
	}
	var manifest []byte
	fxDir := filepath.Join(home, "AppData", "Local", "Temp", "opencode", "stock-fixtures")
	checked := map[string]bool{}
	for _, a := range b1.Artifacts {
		if a.Path == "ScriptManifest.json" {
			manifest = a.Bytes
		}
		for id, p := range want.GraphID2Path {
			if a.Path != id {
				continue
			}
			name := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
			stock, err := os.ReadFile(filepath.Join(fxDir, "mini.stock."+name+".fcg.bin"))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(a.Bytes, stock) {
				t.Fatalf("mini %s.fcg not byte-identical in session: want=%d got=%d", name, len(stock), len(a.Bytes))
			}
			checked[name] = true
		}
	}
	if len(checked) != 3 {
		t.Fatalf("expected 3 byte-identical graphs, got %+v", checked)
	}
	if manifest == nil {
		t.Fatal("ScriptManifest.json missing")
	}
	if err := json.Unmarshal(manifest, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.GraphID2Path) != 3 || got.GraphID2Path[emit.GraphIDFromPath("./Assets/Lib.fcg", gen.Lookup.ABI().GraphIDPrefixHex)] != "./Assets/Lib.fcg" {
		t.Fatalf("manifest GraphID2Path mismatch: %+v", got.GraphID2Path)
	}
	if len(got.ModuleDepend) != 1 || got.ModuleDepend[0] != "StdLibrary" {
		t.Fatalf("ModuleDepend mismatch: %+v", got.ModuleDepend)
	}
}
