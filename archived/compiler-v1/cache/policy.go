package cache

import "time"

// CachePolicy bounds every machine-local cache layer under one budget:
// L1 parse, L2 graph, L3 bundle, telemetry/shadow logs and orphan staging.
// Quota is combined, not per-layer, so old layers cannot grow without limit
// while a newer layer appears to stay under its own cap.
type CachePolicy struct {
	// MaxBytes is the total retained byte budget for all managed layers.
	// Zero means no quota (used only to measure a baseline).
	MaxBytes int64
	// MinFreeDisk stops further cache writes when the volume has less free
	// space than this. Zero disables the check.
	MinFreeDisk int64
	// MaxAge evicts entries untouched for longer than this, even under quota.
	MaxAge time.Duration
	// RecentUseGrace protects entries touched within this window from
	// maintenance so an in-flight restore or just-written entry is never
	// removed underneath its user.
	RecentUseGrace time.Duration
	// LogMaxBytes rotates an active JSONL log once it exceeds this size.
	LogMaxBytes int64
	// LogMaxFiles caps the number of retained files per log (active + backups).
	LogMaxFiles int
	// PruneAsync lets Put trigger bounded single-flight maintenance without
	// adding to the caller's critical path.
	PruneAsync bool
	// RemoveLegacy deletes pre-v2 cache roots (l1/, bundles/) once v2 is active.
	// Only explicit maintenance enables this; a running compile must never
	// delete directories that another process might still inspect.
	RemoveLegacy bool
}

// DefaultPolicy returns the production cache budget. Values are deliberately
// generous enough to keep warm L2/L3 hit rates while bounding disk growth.
func DefaultPolicy() CachePolicy {
	return CachePolicy{
		MaxBytes:       1 << 30, // 1 GiB combined
		MaxAge:         14 * 24 * time.Hour,
		RecentUseGrace: recentUseGrace,
		LogMaxBytes:    8 << 20, // 8 MiB per active log
		LogMaxFiles:    3,
		PruneAsync:     true,
	}
}
