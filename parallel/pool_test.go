package parallel

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0x626f/gota/workers"
)

func TestRunUsesAtMostThePoolSize(t *testing.T) {
	pool := New(context.Background(), 3)
	defer pool.Close()
	var running, peak atomic.Int32
	failure := errors.New("odd")
	failures := Run(context.Background(), pool, 20, func(_ context.Context, index int) error {
		now := running.Add(1)
		for {
			seen := peak.Load()
			if now <= seen || peak.CompareAndSwap(seen, now) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		running.Add(-1)
		if index%2 == 1 {
			return failure
		}
		return nil
	})
	if peak.Load() > 3 || peak.Load() < 2 {
		t.Fatalf("peak concurrency %d for a pool of 3", peak.Load())
	}
	for index, err := range failures {
		if (index%2 == 1) != errors.Is(err, failure) {
			t.Fatalf("task %d: %v", index, err)
		}
	}
}

func TestDefaultSizeAndNilPool(t *testing.T) {
	pool := New(context.Background(), 0)
	defer pool.Close()
	if pool.Size() != workers.DefaultPoolSize() {
		t.Fatalf("size %d", pool.Size())
	}
	var nilPool *Pool
	order := []int{}
	Run(context.Background(), nilPool, 3, func(_ context.Context, index int) error {
		order = append(order, index)
		return nil
	})
	if nilPool.Size() != 1 || len(order) != 3 || order[0] != 0 || order[2] != 2 {
		t.Fatalf("a nil pool runs tasks in order: %v", order)
	}
}

func TestPanicsCancellationAndClosedPools(t *testing.T) {
	pool := New(context.Background(), 2)
	failures := Run(context.Background(), pool, 1, func(context.Context, int) error { panic("boom") })
	if failures[0] == nil {
		t.Fatal("a panic must become the task's error")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, err := range Run(ctx, pool, 5, func(context.Context, int) error { return nil }) {
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled: %v", err)
		}
	}
	// Closing while tasks wait must not hang: queued ones report ErrClosed.
	release := make(chan struct{})
	result := make(chan []error, 1)
	go func() {
		result <- Run(context.Background(), pool, 6, func(ctx context.Context, _ int) error {
			<-release
			return nil
		})
	}()
	time.Sleep(20 * time.Millisecond)
	go func() {
		time.Sleep(20 * time.Millisecond)
		close(release)
	}()
	pool.Close()
	select {
	case failures := <-result:
		closed := 0
		for _, err := range failures {
			if errors.Is(err, ErrClosed) {
				closed++
			}
		}
		if closed == 0 {
			t.Fatalf("queued tasks of a closed pool: %v", failures)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run hung on a closed pool")
	}
}
