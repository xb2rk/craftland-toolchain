package parallel

import (
	"context"
	"sync"
	"testing"
)

// Every index must run exactly once regardless of worker count;
// callers merge per-index slots in order, so this is the
// determinism contract the pipeline stages rely on.
func TestForContextRunsEveryIndexOnce(t *testing.T) {
	for _, workers := range []int{1, 2, 4, 16} {
		const jobs = 257
		slots := make([]int, jobs)
		var mu sync.Mutex
		ForContext(context.Background(), workers, jobs, func(_, i int) {
			mu.Lock()
			slots[i]++
			mu.Unlock()
		})
		for i, n := range slots {
			if n != 1 {
				t.Fatalf("workers=%d index %d ran %d times, want 1", workers, i, n)
			}
		}
	}
}

func TestForContextEdgeCounts(t *testing.T) {
	ran := 0
	ForContext(context.Background(), 4, 0, func(_, _ int) { ran++ })
	ForContext(context.Background(), 0, -3, func(_, _ int) { ran++ })
	ForContext(context.Background(), 4, 1, func(_, _ int) { ran++ })
	if ran != 1 {
		t.Fatalf("ran = %d, want 1", ran)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ForContext(ctx, 4, 10, func(_, _ int) { ran++ })
	if ran != 1 {
		t.Fatalf("cancelled context ran extra work: ran = %d, want 1", ran)
	}
}
