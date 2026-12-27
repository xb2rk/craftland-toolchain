package session_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/config"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/session"
	"craftland/compiler-v2/source"
	"craftland/compiler-v2/toolchain"
)

// Stock writes a .fccb assembly only for headers in the transitive
// import closure of graph files (probed on stock 1.14.0: direct
// import, transitive import, and no import at all). Unreachable
// headers must not produce artifacts.
func TestSessionAssemblyOnlyForReachableHeaders(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	toolchainDir := filepath.Join(home, ".vscode", "extensions", "craftlandstudio.ffugclanguage-1.12.0", "library", "release")
	if _, err := os.Stat(filepath.Join(toolchainDir, "fccompile.exe")); err != nil {
		t.Skipf("pinned toolchain not present: %v", err)
	}
	assets := t.TempDir()
	files := map[string]string{
		"Used.fcc":   "enum UsedEnum { A = 0 }\n",
		"Orphan.fcc": "enum OrphanEnum { X = 0 }\n",
		"Unused.fcc": "enum UnusedEnum { Y = 0 }\n",
		"Mid.fcc":    "import \"./Orphan.fcc\" as O\n\ncomponent Holder { V OrphanEnum }\n",
		"Graph.fcg":  "import \"./Used.fcc\" as U\nimport \"./Mid.fcc\" as M\n\nstatic graph G {\n  V UsedEnum = UsedEnum.A\n}\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(assets, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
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
	bundle, diags := session.Compile(context.Background(), gen, session.Options{Workers: 2})
	if len(diags) != 0 || bundle == nil {
		t.Fatalf("compile: %+v", diags)
	}
	prefix := gen.Lookup.ABI().GraphIDPrefixHex
	suffix := gen.Lookup.ABI().FCCBSuffix
	want := map[string]bool{
		emit.GraphIDFromPath("./Assets/Used.fcc", prefix) + suffix:   true,
		emit.GraphIDFromPath("./Assets/Mid.fcc", prefix) + suffix:    true,
		emit.GraphIDFromPath("./Assets/Orphan.fcc", prefix) + suffix: true,
		emit.GraphIDFromPath("./Assets/Unused.fcc", prefix) + suffix: false,
	}
	seen := map[string]bool{}
	for _, a := range bundle.Artifacts {
		if a.Kind == contract.ArtifactAssembly {
			seen[a.Path] = true
		}
	}
	for path, shouldExist := range want {
		if shouldExist && !seen[path] {
			t.Errorf("missing assembly artifact %s (reachable header)", path)
		}
		if !shouldExist && seen[path] {
			t.Errorf("unexpected assembly artifact %s (unreachable header)", path)
		}
	}
}
