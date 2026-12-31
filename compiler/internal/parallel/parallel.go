// Package parallel provides the deterministic worker pool shared by the
// compiler pipeline stages. It carries no compiler types: callers own the
// per-index result slots and merge them in canonical order.
package parallel

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
)

// DefaultWorkers is the default parallelism cap for compile work.
// Measured on PVZ cold compile: 4 workers beat 8/16 (contention
// grows CPU totals without reducing wall time), so defaults
// stay modest; callers may still pass explicit counts.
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

// Effective maps a caller-configured worker count to the
// count the pool should run: <=0 means the default cap.
// Pipeline stages take explicit counts (configurable via
// backend/studiowrap config) instead of reading the default
// themselves, so tuning stays a caller decision.
// (Named Effective, not Resolve: lower/emit ban the Resolve
// selector as a sema resolution entry point.)
func Effective(workers int) int {
	if workers <= 0 {
		return DefaultWorkers()
	}
	return workers
}

// Map runs fn(i) for every index in [0, jobs) on the pool
// and returns the per-index results in index order — the
// ordered-map shape every pipeline stage merges back
// deterministically. On context cancellation unclaimed
// slots keep their zero value.
func Map[T any](ctx context.Context, workers, jobs int, fn func(i int) T) []T {
	out := make([]T, max(0, jobs))
	ForContext(ctx, workers, jobs, func(_, i int) {
		out[i] = fn(i)
	})
	return out
}

// ForContext runs fn(worker, index) for every index in [0, jobs).
// It is the claiming primitive under Map; production sites
// should prefer Map and reach for ForContext only when work
// is not index-result shaped.
// Work is claimed atomically so uneven per-item sizes self-balance;
// results are written into caller-owned per-index slots and merged
// by the caller in canonical order, so worker count never changes
// output. Cancellation stops new claims after the current item.
func ForContext(ctx context.Context, workers, jobs int, fn func(worker, index int)) {
	if jobs <= 0 {
		return
	}
	workers = min(max(1, workers), jobs)
	if workers == 1 {
		for i := 0; i < jobs; i++ {
			if ctx.Err() != nil {
				return
			}
			fn(0, i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				i := int(next.Add(1) - 1)
				if i >= jobs {
					return
				}
				fn(worker, i)
			}
		}(w)
	}
	wg.Wait()
}
