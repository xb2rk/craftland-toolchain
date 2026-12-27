// Package config holds the single immutable configuration value consumed by
// the compiler-v2 core. Process environment and CLI flags are read only in
// adapters (cmd/ and studiowrap/), then copied into Config; Validate is pure
// and performs no filesystem IO. Existence checks belong to the IO boundary
// (source/toolchain), so a Config value is a complete, reproducible
// description of one compile session.
package config

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	maxDefaultWorkers = 4
	defaultMaxBytes   = 1 << 30 // 1 GiB combined budget (D-057)
	defaultMaxAge     = 14 * 24 * time.Hour
	defaultGrace      = 5 * time.Minute
	defaultLogBytes   = 8 << 20 // 8 MiB per active JSONL log
	defaultLogFiles   = 3
)

// Config is the complete, adapter-supplied configuration for one session.
// Call ApplyDefaults before Validate; treat a validated Config as immutable
// and pass it by value. Cache budget fields are part of Config from day one
// (D-057) so no stage can grow disk usage without a bound.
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
	BuildKind    string // adapter-supplied FCC_BUILD_KIND (preview/editor/publish/build)

	// Combined cache budget across L1/L2/L3 and logs. Zero means "not set"
	// and is filled by ApplyDefaults; negative values are rejected.
	MaxBytes       int64
	MinFreeDisk    int64
	MaxAge         time.Duration
	RecentUseGrace time.Duration
	LogMaxBytes    int64
	LogMaxFiles    int
	PruneAsync     bool
	RemoveLegacy   bool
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

// ApplyDefaults fills only deterministic, environment-free defaults without
// overriding explicit values.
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
	if c.MaxBytes == 0 {
		c.MaxBytes = defaultMaxBytes
	}
	if c.MaxAge == 0 {
		c.MaxAge = defaultMaxAge
	}
	if c.RecentUseGrace == 0 {
		c.RecentUseGrace = defaultGrace
	}
	if c.LogMaxBytes == 0 {
		c.LogMaxBytes = defaultLogBytes
	}
	if c.LogMaxFiles == 0 {
		c.LogMaxFiles = defaultLogFiles
	}
	c.PruneAsync = true
}

// Validate checks the shape of Config without touching the filesystem. It is
// pure and idempotent so adapters and stages can call it safely.
func (c Config) Validate() error {
	if strings.TrimSpace(c.ToolchainDir) == "" {
		return fmt.Errorf("config: toolchain directory required")
	}
	if strings.TrimSpace(c.CompilerPath) == "" {
		return fmt.Errorf("config: compiler path required")
	}
	if strings.TrimSpace(c.CacheRoot) == "" {
		return fmt.Errorf("config: cache root required (adapter must resolve it)")
	}
	if c.Workers < 1 {
		return fmt.Errorf("config: workers must be positive, got %d", c.Workers)
	}
	if c.MaxBytes < 0 || c.MinFreeDisk < 0 || c.LogMaxBytes < 0 {
		return fmt.Errorf("config: negative byte budget")
	}
	if c.MaxAge < 0 || c.RecentUseGrace < 0 {
		return fmt.Errorf("config: negative duration")
	}
	if c.LogMaxFiles < 0 {
		return fmt.Errorf("config: negative log file count")
	}
	return nil
}
