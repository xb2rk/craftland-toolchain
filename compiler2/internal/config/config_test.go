package config

import (
	"path/filepath"
	"testing"

	"craftland/compiler2/internal/contract"
)

func validConfig() Config {
	return Config{
		ProjectRoot:  "/proj",
		AssetsDir:    "/proj/Assets",
		EditorGenDir: "/proj/Temp/editorGen",
		CompilerPath: "/tool/fccompile.exe",
		ToolchainDir: "/tool",
		Kind:         contract.Preview,
	}
}

func TestValidateAcceptsCompleteConfig(t *testing.T) {
	c := validConfig()
	c.ApplyDefaults()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRejectsMissingRequiredPaths(t *testing.T) {
	base := validConfig()
	cases := []Config{}
	c := base
	c.ProjectRoot = ""
	cases = append(cases, c)
	c = base
	c.AssetsDir = ""
	cases = append(cases, c)
	c = base
	c.EditorGenDir = ""
	cases = append(cases, c)
	c = base
	c.CompilerPath = ""
	cases = append(cases, c)
	c = base
	c.Kind = "bogus"
	cases = append(cases, c)
	c = base
	c.Workers = -1
	cases = append(cases, c)
	for i, cfg := range cases {
		if err := cfg.Validate(); err == nil {
			t.Errorf("case %d: expected validation error for %+v", i, cfg)
		}
	}
}

func TestDefaultsFillAssetsAndToolchainDirs(t *testing.T) {
	c := Config{
		ProjectRoot:  "/proj",
		EditorGenDir: "/proj/Temp/editorGen",
		CompilerPath: "/tool/fccompile.exe",
	}
	c.ApplyDefaults()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.AssetsDir != filepath.Join("/proj", "Assets") {
		t.Fatalf("AssetsDir default = %q", c.AssetsDir)
	}
	if c.ToolchainDir != filepath.Dir("/tool/fccompile.exe") {
		t.Fatalf("ToolchainDir default = %q", c.ToolchainDir)
	}
	if c.Kind != contract.Preview {
		t.Fatalf("Kind default = %q, want preview", c.Kind)
	}
}

func TestDefaultWorkersBounded(t *testing.T) {
	if w := DefaultWorkers(); w < 1 || w > 4 {
		t.Fatalf("DefaultWorkers=%d want [1,4]", w)
	}
}
