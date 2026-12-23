// Package config holds the single compile configuration struct.
//
// Design rules (enforced by review + arch guards):
//   - Config is plain data. It never reads the environment, flags or
//     files itself; adapters (cmd, slot wrapper) build it from
//     argv/env and call ApplyDefaults + Validate exactly once.
//   - After validation a Config is treated as immutable for the
//     compile: stages read it, they do not mutate it.
//   - A future config file, if ever needed, is just another loader
//     into this same struct — core code will not change.
package config

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"craftland/compiler2/internal/contract"
)

// Config describes one compile invocation completely. Zero values are
// filled by ApplyDefaults where a sensible default exists; required
// fields are enforced by Validate.
type Config struct {
	// ProjectRoot is the project directory (parent of AssetsDir by
	// default). ProjectID is derived from its base name when empty.
	ProjectRoot  string
	AssetsDir    string
	EditorGenDir string

	// CompilerPath is the pinned stock compiler executable (used for
	// toolchain identity/libraries, never executed by the core).
	// ToolchainDir defaults to its directory and must equal it.
	CompilerPath string
	ToolchainDir string

	// Dialect selection. Empty DialectID accepts the reviewed
	// descriptor matching the toolchain hashes.
	DialectID           string
	DialectProfilesPath string // alternate reviewed descriptor JSON; runtime-only

	Kind     contract.InvocationKind
	Debug    bool
	Optimize bool

	// Workers bounds driver-level parallelism (0 = DefaultWorkers).
	Workers int

	// CacheDir is the machine-local disk-cache root. Empty disables
	// disk caches. Runtime-only: never part of bundle identity.
	CacheDir string
}

// DefaultWorkers is the parallelism cap for compile work. Measured on
// v1 (PVZ cold): 4 workers beat 8/16 — contention in encode/lower
// grew CPU totals without reducing wall time. Default stays modest;
// callers may pass explicit counts.
func DefaultWorkers() int {
	n := runtime.NumCPU()
	if n > 4 {
		n = 4
	}
	if n < 1 {
		n = 1
	}
	return n
}

// ApplyDefaults fills derived fields. It is idempotent.
func (c *Config) ApplyDefaults() {
	if c.Kind == "" {
		c.Kind = contract.Preview
	}
	if c.AssetsDir == "" && c.ProjectRoot != "" {
		c.AssetsDir = filepath.Join(c.ProjectRoot, "Assets")
	}
	if c.ToolchainDir == "" && c.CompilerPath != "" {
		c.ToolchainDir = filepath.Dir(c.CompilerPath)
	}
}

// Validate checks the config after ApplyDefaults. It performs no I/O:
// existence checks belong to the loading stages, which produce better
// errors with context.
func (c Config) Validate() error {
	if strings.TrimSpace(c.ProjectRoot) == "" {
		return fmt.Errorf("config: missing project root")
	}
	if strings.TrimSpace(c.AssetsDir) == "" {
		return fmt.Errorf("config: missing assets dir")
	}
	if strings.TrimSpace(c.EditorGenDir) == "" {
		return fmt.Errorf("config: missing EditorGen dir")
	}
	if strings.TrimSpace(c.CompilerPath) == "" {
		return fmt.Errorf("config: missing compiler path")
	}
	if c.ToolchainDir != "" && c.CompilerPath != "" {
		if filepath.Clean(c.ToolchainDir) != filepath.Clean(filepath.Dir(c.CompilerPath)) && !samePath(c.ToolchainDir, filepath.Dir(c.CompilerPath)) {
			return fmt.Errorf("config: toolchain dir must be the compiler directory")
		}
	}
	switch c.Kind {
	case "", contract.Preview, contract.Publish:
	default:
		return fmt.Errorf("config: invalid kind %q", c.Kind)
	}
	if c.Workers < 0 {
		return fmt.Errorf("config: workers must be >= 0")
	}
	return nil
}

func samePath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
}
