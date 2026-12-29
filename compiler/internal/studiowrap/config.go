// Package studiowrap is the Studio slot adapter: it sits where
// Studio expects the stock fccompile.exe and routes each
// invocation to stock, shadow comparison, or this compiler
// (backend) according to a resolved Config. Serve answers
// every build kind the Studio shell launches it with
// (preview/editor/publish/build): the FCC_BUILD_KIND label
// is computed inside the shell's shared Export pipeline and
// also fires for editor/GameView compiles, so it is
// telemetry, never a reason to send serve back to stock.
// Any serve compile failure falls back to stock. The legacy
// "editor" and "dangerous" mode spellings canonicalize to
// serve in resolveConfig; off/shadow are the only modes
// that keep publish/build stock-owned.
//
// Configuration is Go-native, not machine-env: one
// Config struct resolved from defaults <- JSON config file <-
// wrapper CLI dev flags. Environment variables survive only as
// bootstrap (locating the config file) and as the emergency
// rollback kill-switch, which must work even if the config
// file is broken.
package studiowrap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Version is the build-stamped wrapper version (set via
// -ldflags -X by crafttool bundle; "dev" for local builds).
var Version = "dev"

// Routing modes (Config.Mode). "serve" is the canonical name
// for ours-compiles-into-the-editor-slot (V1 vocabulary);
// "editor" and "dangerous" are accepted as legacy aliases
// and canonicalized to serve in resolveConfig ("dangerous"
// has no separate gate any more: with the shell labeling
// editor compiles as publish/build too, a serve variant
// gated on a second switch only reproduced stock slowness).
const (
	ModeOff       = "off"       // stock passthrough only
	ModeShadow    = "shadow"    // stock publishes; ours compiles aside and compares (telemetry)
	ModeServe     = "serve"     // ours answers every build kind; stock fallback on failure
	ModeEditor    = "editor"    // legacy alias of ModeServe (canonicalized in resolveConfig)
	ModeDangerous = "dangerous" // legacy alias of ModeServe (canonicalized in resolveConfig)
)

// DefaultMode is used when no config file or flag says otherwise:
// serve (ours answers every build kind and falls back to
// stock on any compile failure).
const DefaultMode = ModeServe

// Config is the complete wrapper configuration. JSON field names
// are the on-disk config file format (.fcwrap.json).
type Config struct {
	// Mode is one of off|shadow|serve ("editor" and
	// "dangerous" accepted as legacy aliases of serve).
	Mode string `json:"mode,omitempty"`
	// StockExe overrides stock compiler discovery (empty =
	// env/sibling/release-dir search, see resolveStockExe).
	StockExe string `json:"stockExe,omitempty"`
	// ReleaseDir is the stock release directory handed to
	// backend.LoadInputs (empty = backend's default resolve).
	ReleaseDir string `json:"releaseDir,omitempty"`
	// Workers caps the compile stage pools; 0 = pipeline default.
	Workers int `json:"workers,omitempty"`
	// CacheEnabled toggles the L3 bundle cache for our compiles.
	CacheEnabled bool `json:"cacheEnabled"`
	// CacheRoot is the blobstore root (empty = per-user default).
	CacheRoot string `json:"cacheRoot,omitempty"`
	// CacheMaxBytes/CacheMaxAgeDays bound the cache via
	// blobstore maintenance policy (0/negative = defaults).
	CacheMaxBytes   int64 `json:"cacheMaxBytes,omitempty"`
	CacheMaxAgeDays int   `json:"cacheMaxAgeDays,omitempty"`
	// Allowlist gates projects by basename (case-insensitive)
	// or absolute path; empty allows every project. A
	// non-matching project delegates to stock.
	Allowlist []string `json:"allowlist,omitempty"`
	// TelemetryPath is the JSONL event log (empty = default
	// under the cache root).
	TelemetryPath string `json:"telemetryPath,omitempty"`
	// LockTimeoutSeconds bounds project-lock acquisition.
	LockTimeoutSeconds int `json:"lockTimeoutSeconds,omitempty"`
}

// DefaultConfig returns the built-in defaults (no file, no flags).
func DefaultConfig() Config {
	return Config{
		Mode:         DefaultMode,
		CacheEnabled: true,
	}
}

// LockTimeout resolves the effective lock timeout.
func (c Config) LockTimeout() time.Duration {
	if c.LockTimeoutSeconds <= 0 {
		return 10 * time.Minute
	}
	return time.Duration(c.LockTimeoutSeconds) * time.Second
}

// CacheRootOrDefault resolves the effective cache root.
func (c Config) CacheRootOrDefault() string {
	if c.CacheRoot != "" {
		return c.CacheRoot
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return filepath.Join(".fcwrap-cache")
	}
	return filepath.Join(cache, "craftland-toolchain", "cache")
}

// TelemetryPathOrDefault resolves the effective telemetry path.
func (c Config) TelemetryPathOrDefault() string {
	if c.TelemetryPath != "" {
		return c.TelemetryPath
	}
	return filepath.Join(c.CacheRootOrDefault(), "fcwrap-telemetry.jsonl")
}

// FindConfigFile locates the JSON config file by precedence:
// explicit CLI/env path, then <projectRoot>/.fcwrap.json, then
// <exeDir>/fcwrap.json. Returns "" when none applies/exists.
func FindConfigFile(explicit, projectRoot, exeDir string) string {
	candidates := []string{}
	if explicit != "" {
		candidates = append(candidates, explicit)
	} else {
		if env := os.Getenv("FC_WRAP_CONFIG"); env != "" {
			candidates = append(candidates, env)
		}
		if projectRoot != "" {
			candidates = append(candidates, filepath.Join(projectRoot, ".fcwrap.json"))
		}
		if exeDir != "" {
			candidates = append(candidates, filepath.Join(exeDir, "fcwrap.json"))
		}
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// The file layer is decoded pointer-shaped so presence is
// distinguishable from zero (e.g. cacheEnabled:false must
// override the default true, while an absent field must not).
type fileConfig struct {
	Mode              *string  `json:"mode,omitempty"`
	StockExe          *string  `json:"stockExe,omitempty"`
	ReleaseDir        *string  `json:"releaseDir,omitempty"`
	Workers           *int     `json:"workers,omitempty"`
	CacheEnabled      *bool    `json:"cacheEnabled,omitempty"`
	CacheRoot         *string  `json:"cacheRoot,omitempty"`
	CacheMaxBytes     *int64   `json:"cacheMaxBytes,omitempty"`
	CacheMaxAgeDays   *int     `json:"cacheMaxAgeDays,omitempty"`
	Allowlist         []string `json:"allowlist,omitempty"`
	TelemetryPath     *string  `json:"telemetryPath,omitempty"`
	LockTimeoutSecond *int     `json:"lockTimeoutSeconds,omitempty"`
	// DangerousEnabled is retired (the dangerous gate it
	// fed no longer exists) but stays parsed-and-ignored so
	// slot config files written by the brief installer
	// template era do not trip DisallowUnknownFields and
	// force the whole wrapper off. apply never reads it.
	DangerousEnabled *bool `json:"dangerousEnabled,omitempty"`
}

// apply overlays the file's present fields onto c.
func (f fileConfig) apply(c *Config) {
	if f.Mode != nil {
		c.Mode = *f.Mode
	}
	if f.StockExe != nil {
		c.StockExe = *f.StockExe
	}
	if f.ReleaseDir != nil {
		c.ReleaseDir = *f.ReleaseDir
	}
	if f.Workers != nil {
		c.Workers = *f.Workers
	}
	if f.CacheEnabled != nil {
		c.CacheEnabled = *f.CacheEnabled
	}
	if f.CacheRoot != nil {
		c.CacheRoot = *f.CacheRoot
	}
	if f.CacheMaxBytes != nil {
		c.CacheMaxBytes = *f.CacheMaxBytes
	}
	if f.CacheMaxAgeDays != nil {
		c.CacheMaxAgeDays = *f.CacheMaxAgeDays
	}
	if f.Allowlist != nil {
		c.Allowlist = f.Allowlist
	}
	if f.TelemetryPath != nil {
		c.TelemetryPath = *f.TelemetryPath
	}
	if f.LockTimeoutSecond != nil {
		c.LockTimeoutSeconds = *f.LockTimeoutSecond
	}
}

// loadConfigFileLayer decodes the file into the pointer-shaped
// layer (presence-aware) for merging over defaults.
func loadConfigFileLayer(path string) (fileConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return fileConfig{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var fc fileConfig
	if err := dec.Decode(&fc); err != nil {
		return fileConfig{}, fmt.Errorf("studiowrap: config %s: %w", path, err)
	}
	return fc, nil
}

// devFlags are the wrapper's own CLI-layer flags, extracted from
// argv before stock parsing (Studio never sends them; humans
// driving the slot binary manually do). Highest precedence.
type devFlags struct {
	configPath string
	mode       string
	workers    int
	cacheRoot  string
}

// extractDevFlags pulls -fcwrap-* tokens (either "-flag value"
// or "-flag=value" form) out of argv, returning the cleaned
// stock argv. Unknown -fcwrap-* tokens are also consumed (and
// ignored) so they delegate as unknown stock flags would not.
func extractDevFlags(args []string) ([]string, devFlags) {
	var dev devFlags
	cleaned := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		key, val, hasVal := a, "", false
		if eq := strings.IndexByte(a, '='); eq >= 0 {
			key, val, hasVal = a[:eq], a[eq+1:], true
		}
		next := func() string {
			if hasVal {
				return val
			}
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch key {
		case "-fcwrap-config", "--fcwrap-config":
			dev.configPath = next()
			continue
		case "-fcwrap-mode", "--fcwrap-mode":
			dev.mode = next()
			continue
		case "-fcwrap-workers", "--fcwrap-workers":
			if n, err := strconv.Atoi(next()); err == nil && n > 0 {
				dev.workers = n
			}
			continue
		case "-fcwrap-cache-root", "--fcwrap-cache-root":
			dev.cacheRoot = next()
			continue
		case "-fcwrap-dangerous", "--fcwrap-dangerous":
			// Retired gate: dangerous mode canonicalizes to
			// serve, so the token is consumed as a no-op for
			// argv compatibility with older manual invocations.
			continue
		}
		cleaned = append(cleaned, a)
	}
	return cleaned, dev
}

// envTruthy reports whether an env value enables a switch.
func envTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// rollbackRequested is the emergency kill-switch: env only, by
// design (works even with a broken config file). Both the new
// and V1 spellings are honored.
func rollbackRequested() bool {
	return envTruthy(os.Getenv("FC_WRAP_ROLLBACK")) || envTruthy(os.Getenv("FC_WRAPPER_ROLLBACK"))
}

// resolveConfig builds the effective Config: defaults <- file <-
// dev flags, with the rollback kill-switch forcing ModeOff.
// A malformed config file also forces ModeOff (stock is always
// a safe answer) and reports the error via the warning return.
func resolveConfig(path string, dev devFlags) (Config, string) {
	cfg := DefaultConfig()
	warning := ""
	if path != "" {
		fc, err := loadConfigFileLayer(path)
		if err != nil {
			return Config{Mode: ModeOff, CacheEnabled: true}, err.Error()
		}
		fc.apply(&cfg)
	}
	if dev.mode != "" {
		cfg.Mode = dev.mode
	}
	if dev.workers > 0 {
		cfg.Workers = dev.workers
	}
	if dev.cacheRoot != "" {
		cfg.CacheRoot = dev.cacheRoot
	}
	cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	if cfg.Mode == ModeEditor || cfg.Mode == ModeDangerous {
		cfg.Mode = ModeServe // legacy alias canonicalization
	}
	if cfg.Mode == "" {
		cfg.Mode = DefaultMode
	}
	if rollbackRequested() {
		cfg.Mode = ModeOff
		warning = "rollback-env"
	}
	return cfg, warning
}
