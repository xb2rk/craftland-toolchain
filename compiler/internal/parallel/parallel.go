// Package parallel provides the deterministic worker pool shared by the
// compiler pipeline stages. It carries no compiler types: callers own the
// per-index result slots and merge them in canonical order.
package parallel

import (
	"context"
	"sync"
	"sync/atomic"
)

// ForContext runs fn(worker, index) for every index in [0, jobs).
// Work is claimed atomically so uneven graph sizes self-balance; results are
// written into caller-owned per-index slots and merged by the caller in
// canonical order. Cancellation stops new claims after the current item.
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
