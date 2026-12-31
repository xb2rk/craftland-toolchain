package studiowrap

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"craftland/compiler-v2/config"
)

func TestParseArgsAndRouteGate(t *testing.T) {
	req, route := ParseArgs([]string{"-i", "Assets", "-o", "compiled", "-e", "EditorGen", "-s", "EditorGen/EditorGenSymbol.json", "-g", "-bnd", "---"})
	if route != RouteEmitter || req.InputDir != "Assets" || req.OutputDir != "compiled" || !req.Generate || req.Boundary != "---" {
		t.Fatalf("parse failed: %+v %v", req, route)
	}
	if _, r := ParseArgs([]string{"-ver"}); r != RouteDelegate {
		t.Fatal("version flag must delegate")
	}
	if _, r := ParseArgs([]string{"-i", "A;B", "-o", "O", "-e", "E", "-s", "S"}); r != RouteDelegate {
		t.Fatal("multiple inputs must delegate")
	}
	if ResolveRoute("publish", RouteEmitter) != RouteStockDirect || ResolveRoute("build", RouteEmitter) != RouteStockDirect {
		t.Fatal("publish/build must be stock-direct")
	}
	if ResolveRoute("preview", RouteEmitter) != RouteEmitter {
		t.Fatal("preview must use emitter")
	}
}

func TestRunMiniSlotOutputAtomic(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	dir := filepath.Join(home, ".vscode", "extensions", "craftlandstudio.ffugclanguage-1.12.0", "library", "release")
	out := t.TempDir()
	cache := filepath.Join(t.TempDir(), "cache")
	cfg := config.Config{ToolchainDir: dir, CompilerPath: filepath.Join(dir, "fccompile.exe"), Workers: 2}
	editorGen := filepath.Join(home, "Documents", "Craftland Studio", "Projects", "PlantsVsZombiesFCC", "Temp", "UGCLanguage", "editorGen")
	if _, err := os.Stat(filepath.Join(editorGen, "EditorGenSymbol.json")); err != nil {
		t.Skipf("real EditorGen unavailable: %v", err)
	}
	args := []string{
		"-i", filepath.Join(root, "compiler", "testdata", "fixtures", "mini", "Assets"),
		"-o", out, "-e", editorGen,
		"-s", filepath.Join(editorGen, "EditorGenSymbol.json"), "-g",
	}
	route, err := Run(context.Background(), cfg, args, cache)
	if err != nil {
		t.Fatalf("slot run failed (route=%v): %v", route, err)
	}
	if route != RouteEmitter {
		t.Fatalf("route = %v", route)
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) < 4 {
		t.Fatalf("output missing: %d entries err=%v", len(entries), err)
	}
	if _, err := os.Stat(filepath.Join(cache, "logs", "telemetry.jsonl")); err != nil {
		t.Fatalf("telemetry missing: %v", err)
	}
}
