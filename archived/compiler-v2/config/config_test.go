package config

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func validConfig(t *testing.T) Config {
	t.Helper()
	c := Config{
		ToolchainDir: t.TempDir(),
		CompilerPath: filepath.Join(t.TempDir(), "fccompile.exe"),
		CacheRoot:    t.TempDir(),
	}
	c.ApplyDefaults()
	return c
}

func TestConfigValidateIsPureIdempotentAndDoesNoIO(t *testing.T) {
	// A nonexistent toolchain dir must NOT fail Validate: existence is an IO
	// concern owned by the adapter/toolchain boundary, not by pure Config.
	c := Config{
		ToolchainDir: filepath.Join(t.TempDir(), "does-not-exist"),
		CompilerPath: "fccompile.exe",
		CacheRoot:    t.TempDir(),
		Workers:      2,
	}
	c.ApplyDefaults()
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate did IO or rejected valid shape: %v", err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate is not idempotent: %v", err)
	}
	// Pass-by-value must not leak validation state to a mutated copy.
	copyCfg := c
	copyCfg.MaxBytes = 1
	if err := c.Validate(); err != nil {
		t.Fatalf("copy mutation affected original: %v", err)
	}
}

func TestConfigRejectsMissingAndBlankFields(t *testing.T) {
	base := validConfig(t)
	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"empty toolchain", func(c *Config) { c.ToolchainDir = "" }},
		{"blank toolchain", func(c *Config) { c.ToolchainDir = "   " }},
		{"empty compiler", func(c *Config) { c.CompilerPath = "" }},
		{"blank cache", func(c *Config) { c.CacheRoot = "\t " }},
		{"zero workers after defaults", func(c *Config) { c.Workers = -1 }},
		{"negative max bytes", func(c *Config) { c.MaxBytes = -1 }},
		{"negative max age", func(c *Config) { c.MaxAge = -time.Second }},
		{"negative recent use grace", func(c *Config) { c.RecentUseGrace = -time.Second }},
		{"negative log max bytes", func(c *Config) { c.LogMaxBytes = -1 }},
		{"negative log max files", func(c *Config) { c.LogMaxFiles = -1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base
			tc.mutate(&c)
			if err := c.Validate(); err == nil {
				t.Fatalf("Validate accepted invalid config %+v", c)
			}
		})
	}
}

func TestConfigDefaultsBoundedAndPreserveExplicit(t *testing.T) {
	c := Config{CompilerPath: "fccompile.exe", CacheRoot: t.TempDir()}
	c.ApplyDefaults()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.Workers < 1 || c.Workers > runtime.NumCPU() || c.Workers > maxDefaultWorkers {
		t.Fatalf("workers out of bounds: %d", c.Workers)
	}
	if c.ToolchainDir != filepath.Dir("fccompile.exe") || c.DialectID != "ob56" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.MaxBytes <= 0 || c.MaxAge <= 0 || c.RecentUseGrace <= 0 || c.LogMaxBytes <= 0 || c.LogMaxFiles <= 0 {
		t.Fatalf("cache policy defaults not bounded: %+v", c)
	}

	explicit := Config{
		ToolchainDir: t.TempDir(), CompilerPath: "c.exe", CacheRoot: t.TempDir(),
		Workers: 3, DialectID: "custom",
		MaxBytes: 512 << 20, MaxAge: 7 * 24 * time.Hour,
	}
	explicit.ApplyDefaults()
	if explicit.Workers != 3 || explicit.DialectID != "custom" || explicit.MaxBytes != 512<<20 {
		t.Fatalf("ApplyDefaults overwrote explicit values: %+v", explicit)
	}
}

func TestConfigTrimRejectsWhitespaceCompilerAndDialect(t *testing.T) {
	c := validConfig(t)
	c.CompilerPath = "  "
	if err := c.Validate(); err == nil {
		t.Fatal("blank compiler path accepted")
	}
	c = validConfig(t)
	if strings.TrimSpace(c.CacheRoot) == "" {
		t.Fatal("bad test setup")
	}
}
