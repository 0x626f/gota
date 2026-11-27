package workers

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestBatchUsesAtMostThePoolSize(t *testing.T) {
	pool := NewTaskPool(context.Background(), 3)
	defer pool.Close()
	var running, peak atomic.Int32
	failure := errors.New("odd")
	failures := Batch(context.Background(), pool, 20, func(_ context.Context, index int) error {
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

func TestTaskPoolDefaultSizeAndNilPool(t *testing.T) {
	pool := NewTaskPool(context.Background(), 0)
	defer pool.Close()
	if pool.WorkerCount() != DefaultPoolSize() || pool.QueueSize() != DefaultPoolSize() {
		t.Fatalf("workers %d queue %d", pool.WorkerCount(), pool.QueueSize())
	}
	order := []int{}
	Batch(context.Background(), nil, 3, func(_ context.Context, index int) error {
		order = append(order, index)
		return nil
	})
	if len(order) != 3 || order[0] != 0 || order[2] != 2 {
		t.Fatalf("a nil pool runs tasks in order: %v", order)
	}
}

func TestBatchPanicsCancellationAndStoppedPools(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	pool := NewTaskPool(ctx, 2)
	failures := Batch(context.Background(), pool, 1, func(context.Context, int) error { panic("boom") })
	if failures[0] == nil {
		t.Fatal("a panic must become the task's error")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, err := range Batch(canceled, pool, 5, func(context.Context, int) error { return nil }) {
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled: %v", err)
		}
	}
	// Stopping the pool while tasks wait must not hang: queued ones report ErrClosed.
	release := make(chan struct{})
	result := make(chan []error, 1)
	go func() {
		result <- Batch(context.Background(), pool, 6, func(ctx context.Context, _ int) error {
			<-release
			return nil
		})
	}()
	time.Sleep(20 * time.Millisecond)
	go func() {
		time.Sleep(20 * time.Millisecond)
		close(release)
	}()
	stop()
	select {
	case failures := <-result:
		closed := 0
		for _, err := range failures {
			if errors.Is(err, ErrClosed) {
				closed++
			}
		}
		if closed == 0 {
			t.Fatalf("queued tasks of a stopped pool: %v", failures)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Batch hung on a stopped pool")
	}
}

func TestBatchOnAClosedPool(t *testing.T) {
	pool := NewTaskPool(context.Background(), 1)
	release := make(chan struct{})
	result := make(chan []error, 1)
	go func() {
		result <- Batch(context.Background(), pool, 4, func(context.Context, int) error {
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
		for _, err := range failures {
			if err != nil && !errors.Is(err, ErrClosed) {
				t.Fatalf("closed pool: %v", failures)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Batch hung on a closed pool")
	}
	pool.Wait()
	for _, err := range Batch(context.Background(), pool, 2, func(context.Context, int) error { return nil }) {
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("batch after close: %v", err)
		}
	}
}
