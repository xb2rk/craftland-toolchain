// Package studiowrap is the Studio slot adapter: it sits where
// Studio expects the stock fccompile.exe and routes each
// invocation to stock, shadow comparison, or this compiler
// (backend) according to a resolved Config. Serve/editor own
// the editor/debug flows (preview/editor kinds: UI save,
// auto-save, play preview); publish/build invocations go to
// stock unless the dangerous mode — the explicit experiment
// switch for answering publish/build with this compiler —
// is unlocked by env or by slot-local consent (see
// Config.DangerousLocal).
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
// "editor" is accepted as a legacy alias and canonicalized to
// serve in resolveConfig.
const (
	ModeOff       = "off"       // stock passthrough only
	ModeShadow    = "shadow"    // stock publishes; ours compiles aside and compares (telemetry)
	ModeServe     = "serve"     // ours compiles into the editor slot for fast preview/run
	ModeEditor    = "editor"    // legacy alias of ModeServe (canonicalized in resolveConfig)
	ModeDangerous = "dangerous" // ours may answer publish/build too; doubly gated, see Run
)

// DefaultMode is used when no config file or flag says otherwise:
// serve (ours answers preview/editor builds and falls back
// to stock on failure; publish/build stay stock-owned unless
// dangerous mode is unlocked).
const DefaultMode = ModeServe

// Config is the complete wrapper configuration. JSON field names
// are the on-disk config file format (.fcwrap.json).
type Config struct {
	// Mode is one of off|shadow|serve|dangerous
	// ("editor" accepted as alias of serve).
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
	// or absolute path; empty allows every project. The
	// dangerous mode additionally requires an explicit match.
	Allowlist []string `json:"allowlist,omitempty"`
	// TelemetryPath is the JSONL event log (empty = default
	// under the cache root).
	TelemetryPath string `json:"telemetryPath,omitempty"`
	// LockTimeoutSeconds bounds project-lock acquisition.
	LockTimeoutSeconds int `json:"lockTimeoutSeconds,omitempty"`
	// DangerousEnv is one unlock switch for the dangerous
	// mode, set in the environment at runtime
	// (FC_WRAP_DANGEROUS) or by the -fcwrap-dangerous dev
	// flag.
	DangerousEnv bool `json:"-"`
	// DangerousLocal is the slot-local consent switch: true
	// when the wrapper's own slot directory config
	// (fcwrap.json beside the binary, written by the
	// installer and never committable) carries
	// "dangerousEnabled": true. It exists so a desktop
	// Studio launch — whose process environment the user
	// cannot set — can still unlock dangerous mode, while a
	// committable project config alone never can: intent
	// (mode dangerous + allowlist) may live in the project
	// file, consent lives on the machine.
	DangerousLocal bool `json:"-"`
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
	// DangerousEnabled is parsed only so the slot-local file
	// may carry it without tripping DisallowUnknownFields;
	// apply deliberately ignores it — consent is honored
	// solely through slotDangerousConsent on the slot file.
	DangerousEnabled *bool `json:"dangerousEnabled,omitempty"`
}

// slotDangerousConsent reports the machine-local dangerous
// consent: true only when <exeDir>/fcwrap.json exists and
// carries "dangerousEnabled": true. Missing, malformed or
// false config never consents. The slot file is read
// independently of the main config precedence so project
// intent (mode dangerous + allowlist) and machine consent
// compose instead of one file shadowing the other. With no
// project config present the slot file IS the located
// config (FindConfigFile falls through to it), so the
// one-file desktop setup — mode+allowlist+dangerousEnabled
// all in fcwrap.json beside the binary — works as-is; the
// project .fcwrap.json remains an optional per-project
// override surface, never a requirement for dangerous.
func slotDangerousConsent(exeDir string) bool {
	data, err := os.ReadFile(filepath.Join(exeDir, "fcwrap.json"))
	if err != nil {
		return false
	}
	var probe struct {
		DangerousEnabled *bool `json:"dangerousEnabled"`
	}
	if json.Unmarshal(data, &probe) != nil || probe.DangerousEnabled == nil {
		return false
	}
	return *probe.DangerousEnabled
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
	dangerous  bool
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
			dev.dangerous = true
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
	if cfg.Mode == ModeEditor {
		cfg.Mode = ModeServe // legacy alias canonicalization
	}
	if cfg.Mode == "" {
		cfg.Mode = DefaultMode
	}
	cfg.DangerousEnv = envTruthy(os.Getenv("FC_WRAP_DANGEROUS")) || dev.dangerous
	if rollbackRequested() {
		cfg.Mode = ModeOff
		warning = "rollback-env"
	}
	return cfg, warning
}
