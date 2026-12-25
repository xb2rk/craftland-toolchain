// Package config holds the single immutable configuration value consumed by
// the compiler-v2 core. Process environment and CLI flags are read only in
// adapters (cmd/ and studiowrap/), then copied into Config; no core package
// reads ambient state. This makes a Config value a complete, reproducible
// description of one compile session.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const maxDefaultWorkers = 4

// Config is the complete, adapter-supplied configuration for one session.
// Call ApplyDefaults before Validate, and do not mutate a Config after
// Validate: downstream packages treat it as immutable.
type Config struct {
	ToolchainDir string
	CompilerPath string
	AssetsDir    string
	EditorGenDir string
	CacheRoot    string
	DialectID    string
	Workers      int
	Debug        bool
	Optimize     bool
	validated    bool
}

// DefaultWorkers bounds parallelism to avoid oversubscribing the machine
// while still overlapping independent per-file work. Merge order is canonical
// so worker count never changes output bytes.
func DefaultWorkers() int {
	n := runtime.NumCPU()
	if n > maxDefaultWorkers {
		n = maxDefaultWorkers
	}
	if n < 1 {
		n = 1
	}
	return n
}

// ApplyDefaults fills only deterministic, environment-free defaults.
func (c *Config) ApplyDefaults() {
	if c.Workers == 0 {
		c.Workers = DefaultWorkers()
	}
	if c.ToolchainDir == "" && c.CompilerPath != "" {
		c.ToolchainDir = filepath.Dir(c.CompilerPath)
	}
	if c.DialectID == "" {
		c.DialectID = "ob56"
	}
}

// Validate fails closed on missing required paths and marks the value as
// validated. Adapters must supply absolute or clearly scoped paths; the core
// never guesses a machine-local location.
func (c *Config) Validate() error {
	if c.validated {
		return fmt.Errorf("config: already validated; treat as immutable")
	}
	if c.ToolchainDir == "" {
		return fmt.Errorf("config: toolchain directory required")
	}
	if c.CompilerPath == "" {
		return fmt.Errorf("config: compiler path required")
	}
	if c.CacheRoot == "" {
		return fmt.Errorf("config: cache root required (adapter must resolve it)")
	}
	if c.Workers < 1 {
		return fmt.Errorf("config: workers must be positive, got %d", c.Workers)
	}
	if _, err := os.Stat(c.ToolchainDir); err != nil {
		return fmt.Errorf("config: toolchain directory: %w", err)
	}
	c.validated = true
	return nil
}
