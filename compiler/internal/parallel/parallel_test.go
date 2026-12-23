package parallel

import (
	"context"
	"sync/atomic"
	"testing"
)

func TestForContextRunsEveryIndexExactlyOnce(t *testing.T) {
	for _, workers := range []int{1, 2, 4, 16} {
		const n = 257
		slots := make([]int, n)
		var total atomic.Int64
		ForContext(context.Background(), workers, n, func(_, i int) {
			slots[i] = i*2 + 1
			total.Add(1)
		})
		if total.Load() != n {
			t.Fatalf("workers=%d: ran %d jobs, want %d", workers, total.Load(), n)
		}
		for i := range slots {
			if slots[i] != i*2+1 {
				t.Fatalf("workers=%d: slot %d = %d, results must be worker-count independent", workers, i, slots[i])
			}
		}
	}
}

func TestForContextCancellationStopsClaims(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var ran atomic.Int64
	ForContext(ctx, 4, 100, func(_, _ int) { ran.Add(1) })
	if ran.Load() != 0 {
		t.Fatalf("cancelled context ran %d jobs, want 0", ran.Load())
	}
}

func TestForContextZeroJobsIsNoop(t *testing.T) {
	ForContext(context.Background(), 4, 0, func(_, _ int) {
		t.Fatal("job ran with zero jobs")
	})
}

func TestDefaultWorkersBounded(t *testing.T) {
	if w := DefaultWorkers(); w < 1 || w > 4 {
		t.Fatalf("DefaultWorkers() = %d, want within [1,4] (measured cap)", w)
	}
}
