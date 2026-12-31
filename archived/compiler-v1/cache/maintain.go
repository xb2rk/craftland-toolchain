package cache

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const maintenanceDelay = 400 * time.Millisecond

type maintenanceCandidate struct {
	path  string
	isDir bool
	bytes int64
	mod   time.Time
	entry cacheEntry
}

// Maintain enforces one combined budget over L1/L2/L3, logs and legacy
// layouts. Age expiry runs first, then quota eviction in oldest-first order.
// Entries inside RecentUseGrace or holding an entry stripe lock are skipped
// rather than deleted underneath a live compile.
func (s *Store) Maintain(p CachePolicy) (removed int, freed int64, err error) {
	if s == nil {
		return 0, 0, fmt.Errorf("cache: nil store")
	}
	if p.MaxBytes < 0 {
		return 0, 0, fmt.Errorf("cache: negative byte budget")
	}
	s.sweepOrphans()
	if p.RemoveLegacy {
		removed, freed, err = s.removeLegacyLayouts()
		if err != nil {
			return removed, freed, err
		}
	}

	logRemoved, logFreed, err := s.rotateLogs(p)
	removed += logRemoved
	freed += logFreed
	if err != nil {
		return removed, freed, err
	}

	candidates, activeLogBytes, err := s.collectCandidates()
	if err != nil {
		return removed, freed, err
	}
	total := activeLogBytes
	for _, c := range candidates {
		total += c.bytes
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].mod.Equal(candidates[j].mod) {
			return candidates[i].path < candidates[j].path
		}
		return candidates[i].mod.Before(candidates[j].mod)
	})

	now := time.Now()
	// Pass 1: expiry by age, independent of the byte budget.
	if p.MaxAge > 0 {
		cutoff := now.Add(-p.MaxAge)
		for _, c := range candidates {
			if !c.mod.Before(cutoff) {
				continue
			}
			r, f := s.removeCandidate(c, p.RecentUseGrace)
			if r {
				removed++
				freed += f
				total -= f
			}
		}
	}
	// Pass 2: quota eviction, oldest first.
	if p.MaxBytes > 0 {
		for _, c := range candidates {
			if total <= p.MaxBytes {
				break
			}
			r, f := s.removeCandidate(c, p.RecentUseGrace)
			if r {
				removed++
				freed += f
				total -= f
			}
		}
	}
	return removed, freed, nil
}

// MaintainAsync schedules bounded single-flight maintenance without blocking
// the caller. Requests arriving while a pass is running are coalesced into one
// follow-up pass so the last Put is never left unpruned.
func (s *Store) MaintainAsync(p CachePolicy) {
	if s == nil || !p.PruneAsync {
		return
	}
	p.RemoveLegacy = false
	s.pending.Store(true)
	if !s.active.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.active.Store(false)
		for {
			time.Sleep(maintenanceDelay)
			if !s.pending.Swap(false) {
				return
			}
			_, _, _ = s.Maintain(p)
		}
	}()
}

// removeLegacyLayouts deletes pre-v2 cache roots once the v2 layout is active.
// Deleting them before v2 exists would destroy the only live cache.
func (s *Store) removeLegacyLayouts() (removed int, freed int64, err error) {
	v2 := filepath.Join(s.root, "v2")
	if _, err := os.Stat(v2); err != nil {
		if os.IsNotExist(err) {
			return 0, 0, nil
		}
		return 0, 0, err
	}
	for _, name := range []string{"l1", "bundles"} {
		dir := filepath.Join(s.root, name)
		info, err := os.Stat(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return removed, freed, err
		}
		if !info.IsDir() {
			continue
		}
		size, err := dirSize(dir)
		if err != nil {
			return removed, freed, err
		}
		if err := os.RemoveAll(dir); err != nil {
			return removed, freed, err
		}
		removed++
		freed += size
	}
	return removed, freed, nil
}

func (s *Store) collectCandidates() ([]maintenanceCandidate, int64, error) {
	var candidates []maintenanceCandidate
	entries, err := s.entries()
	if err != nil {
		return nil, 0, err
	}
	for _, e := range entries {
		candidates = append(candidates, maintenanceCandidate{
			path: e.dir, isDir: true, bytes: e.bytes, mod: e.mod, entry: e,
		})
	}
	activeLogBytes := int64(0)
	v2 := filepath.Join(s.root, "v2")
	err = filepath.WalkDir(v2, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		// L3 is handled by entries() with stripe-lock protection.
		rel, err := filepath.Rel(v2, path)
		if err != nil {
			return err
		}
		if rel == "l3" || strings.HasPrefix(rel, "l3"+string(filepath.Separator)) {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".cache-") || strings.HasPrefix(d.Name(), ".parse-") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		candidates = append(candidates, maintenanceCandidate{
			path: path, bytes: info.Size(), mod: info.ModTime(),
		})
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	for _, name := range []string{"telemetry.jsonl", "shadow.jsonl"} {
		matches, err := filepath.Glob(filepath.Join(s.root, name+"*"))
		if err != nil {
			return nil, 0, err
		}
		for _, path := range matches {
			info, err := os.Stat(path)
			if err != nil {
				continue
			}
			if info.Name() == name {
				activeLogBytes += info.Size()
			} else {
				candidates = append(candidates, maintenanceCandidate{
					path: path, bytes: info.Size(), mod: info.ModTime(),
				})
			}
		}
	}
	return candidates, activeLogBytes, nil
}

func (s *Store) removeCandidate(c maintenanceCandidate, grace time.Duration) (bool, int64) {
	if c.isDir {
		reclaimed, deleted, err := s.removeEntry(c.entry, true, grace)
		if err != nil || !deleted {
			return false, 0
		}
		return true, reclaimed
	}
	if err := os.Remove(c.path); err != nil {
		// A Windows reader may still hold the blob; skip without failing.
		if errors.Is(err, os.ErrNotExist) {
			return false, 0
		}
		return false, 0
	}
	return true, c.bytes
}

func (s *Store) rotateLogs(p CachePolicy) (removed int, freed int64, err error) {
	if p.LogMaxBytes <= 0 {
		return 0, 0, nil
	}
	for _, name := range []string{"telemetry.jsonl", "shadow.jsonl"} {
		path := filepath.Join(s.root, name)
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return removed, freed, err
		}
		if info.Size() <= p.LogMaxBytes {
			continue
		}
		r, f, err := rotateOneLog(path, p.LogMaxFiles)
		removed += r
		freed += f
		if err != nil {
			return removed, freed, err
		}
	}
	return removed, freed, nil
}

func rotateOneLog(path string, maxFiles int) (removed int, freed int64, err error) {
	backup := func(n int) string { return fmt.Sprintf("%s.%d", path, n) }
	if maxFiles <= 0 {
		matches, err := filepath.Glob(path + ".*")
		if err != nil {
			return 0, 0, err
		}
		for _, m := range matches {
			if info, err := os.Stat(m); err == nil {
				freed += info.Size()
			}
			if err := os.Remove(m); err == nil {
				removed++
			}
		}
		return removed, freed, os.Rename(path, path+".1")
	}
	if info, err := os.Stat(backup(maxFiles)); err == nil {
		freed += info.Size()
		if err := os.Remove(backup(maxFiles)); err == nil {
			removed++
		}
	}
	for i := maxFiles - 1; i >= 1; i-- {
		src := backup(i)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		dst := backup(i + 1)
		if _, err := os.Stat(dst); err == nil {
			if info, err := os.Stat(dst); err == nil {
				freed += info.Size()
			}
			_ = os.Remove(dst)
		}
		if err := os.Rename(src, dst); err != nil {
			return removed, freed, err
		}
	}
	if err := os.Rename(path, backup(1)); err != nil {
		return removed, freed, err
	}
	return removed, freed, os.WriteFile(path, nil, 0o644)
}
