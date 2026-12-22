package studiowrap

import (
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// resolveMode maps FC_WRAPPER_MODE/FC_WRAPPER_ROLLBACK to a routing mode.
// Unknown values and rollback pin resolve to stock-direct reasons, never
// silently to the emitter.
func resolveMode(rawMode, rollback string) (mode, reason string) {
	if envTruthy(rollback) {
		return "off", "rollback"
	}
	switch strings.ToLower(strings.TrimSpace(rawMode)) {
	case "", "serve":
		return "serve", ""
	case "shadow":
		return "shadow", ""
	case "off":
		return "off", "mode-off"
	default:
		return "", "unsupported-mode:" + strings.TrimSpace(rawMode)
	}
}

func envTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// projectAllowed implements pilot/allowlist routing. An empty allowlist or
// "*" allows every project. Entries are comma/semicolon separated and may be
// a project basename (case-insensitive) or a path resolved against cwd.
func projectAllowed(raw, rootAbs, cwd string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "*" {
		return true
	}
	base := strings.ToLower(filepath.Base(filepath.Clean(rootAbs)))
	for _, item := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' }) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if item == "*" {
			return true
		}
		if strings.EqualFold(item, base) {
			return true
		}
		if sameLocalPath(resolvePath(cwd, item), rootAbs) {
			return true
		}
	}
	return false
}

func resolveWorkers(cfg Config) int {
	workers := cfg.Workers
	if workers <= 0 {
		if raw := cfg.Getenv("FC_WRAPPER_WORKERS"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				workers = n
			}
		}
	}
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
		if workers < 1 {
			workers = 1
		}
		if workers > 4 {
			workers = 4
		}
	}
	return workers
}
