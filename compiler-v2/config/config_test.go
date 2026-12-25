package config

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestConfigRejectsMissingToolchainDir(t *testing.T) {
	c := Config{CompilerPath: filepath.Join("missing", "fccompile.exe")}
	if err := c.Validate(); err == nil {
		t.Fatal("Validate accepted missing toolchain directory")
	}
}

func TestConfigValidateSetsWorkers(t *testing.T) {
	dir := t.TempDir()
	c := Config{
		CompilerPath: filepath.Join(dir, "fccompile.exe"),
		CacheRoot:    t.TempDir(),
		Workers:      0,
	}
	c.ApplyDefaults()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.Workers < 1 || c.Workers > runtime.NumCPU() {
		t.Fatalf("workers out of bounds: %d", c.Workers)
	}
	negative := c
	negative.Workers = -1
	negative.validated = false
	if err := negative.Validate(); err == nil {
		t.Fatal("Validate accepted negative workers")
	}
	empty := Config{CompilerPath: filepath.Join(dir, "fccompile.exe")}
	empty.ApplyDefaults()
	if err := empty.Validate(); err == nil {
		t.Fatal("Validate accepted empty CacheRoot")
	}
}
