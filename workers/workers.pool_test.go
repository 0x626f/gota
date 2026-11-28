package workers

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDefaultPoolSize(t *testing.T) {
	expected := max(runtime.NumCPU()-1, 1)

	if got := DefaultPoolSize(); got != expected {
		t.Errorf("expected %d workers, got %d", expected, got)
	}
}

func TestNewPool_UsesDefaultWorkerCount(t *testing.T) {
	ctx := t.Context()

	pool := NewPool(ctx, PoolParams[int]{
		Callback: func(_ int) error { return nil },
	})

	if got := pool.WorkerCount(); got != DefaultPoolSize() {
		t.Errorf("expected %d workers, got %d", DefaultPoolSize(), got)
	}
	if got := pool.QueueSize(); got != pool.WorkerCount() {
		t.Errorf("expected queue size %d, got %d", pool.WorkerCount(), got)
	}
}

func TestNewPool_UsesConfiguredQueueSize(t *testing.T) {
	ctx := t.Context()

	pool := NewPool(ctx, PoolParams[int]{
		Callback:  func(_ int) error { return nil },
		Workers:   2,
		QueueSize: 8,
	})

	if got := pool.QueueSize(); got != 8 {
		t.Errorf("expected queue size 8, got %d", got)
	}
	if got := cap(pool.Queue()); got != 8 {
		t.Errorf("expected queue capacity 8, got %d", got)
	}
}

func TestNewPool_ProcessesQueueFromChannel(t *testing.T) {
	ctx := t.Context()

	result := make(chan int, 3)
	pool := NewPool(ctx, PoolParams[int]{
		Callback: func(value int) error {
			result <- value
			return nil
		},
		Workers: 2,
	})
	pool.Run()

	queue := pool.Queue()
	queue <- 1
	queue <- 2
	queue <- 3

	seen := map[int]bool{}
	for len(seen) < 3 {
		select {
		case value := <-result:
			seen[value] = true
		case <-time.After(100 * time.Millisecond):
			t.Fatal("pool did not process submitted queue items")
		}
	}
}

func TestPool_EnqueueProcessesPayload(t *testing.T) {
	ctx := t.Context()

	result := make(chan int, 1)
	pool := NewPool(ctx, PoolParams[int]{
		Callback: func(value int) error {
			result <- value
			return nil
		},
		Workers: 1,
	})
	pool.Run()

	pool.Enqueue(42)

	select {
	case value := <-result:
		if value != 42 {
			t.Errorf("expected 42, got %d", value)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("pool did not process enqueued payload")
	}
}

func TestPool_ConsumeProcessesSourcePayloads(t *testing.T) {
	ctx := t.Context()

	result := make(chan int, 3)
	pool := NewPool(ctx, PoolParams[int]{
		Callback: func(value int) error {
			result <- value
			return nil
		},
		Workers: 2,
	})
	pool.Run()

	source := make(chan int, 3)
	pool.Consume(source)

	source <- 1
	source <- 2
	source <- 3
	close(source)

	seen := map[int]bool{}
	for len(seen) < 3 {
		select {
		case value := <-result:
			seen[value] = true
		case <-time.After(100 * time.Millisecond):
			t.Fatal("pool did not consume submitted source items")
		}
	}
}

func TestPool_ConsumeUsesRecoveryHandler(t *testing.T) {
	ctx := t.Context()

	recovered := make(chan any, 1)
	pool := NewPool(ctx, PoolParams[int]{
		Callback: func(_ int) error { return nil },
		Workers:  1,
	}).OnRecovery(func(reason any) {
		recovered <- reason
	})

	source := make(chan int, 1)
	pool.Consume(source)
	pool.Close()
	source <- 1

	select {
	case reason := <-recovered:
		if reason == nil {
			t.Fatal("expected non-nil recovery value")
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onRecovery was not called after consume send panicked")
	}
}

func TestNewPool_ProcessesQueueConcurrently(t *testing.T) {
	ctx := t.Context()

	started := make(chan struct{}, 2)
	release := make(chan struct{})
	pool := NewPool(ctx, PoolParams[int]{
		Callback: func(_ int) error {
			started <- struct{}{}
			<-release
			return nil
		},
		Workers: 2,
	})
	pool.Run()

	queue := pool.Queue()
	go func() { queue <- 1 }()
	go func() { queue <- 2 }()

	for range 2 {
		select {
		case <-started:
		case <-time.After(100 * time.Millisecond):
			close(release)
			t.Fatal("expected both workers to process queue items concurrently")
		}
	}

	close(release)
}

func TestPool_CloseAndWait(t *testing.T) {
	ctx := t.Context()

	var count atomic.Int32
	pool := NewPool(ctx, PoolParams[int]{
		Callback: func(_ int) error {
			count.Add(1)
			return nil
		},
		Workers: 2,
	})
	pool.Run()

	queue := pool.Queue()
	queue <- 1
	queue <- 2
	pool.Close()

	done := make(chan struct{})
	go func() {
		pool.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("pool did not stop after queue channel was closed")
	}

	if got := count.Load(); got != 2 {
		t.Errorf("expected 2 processed queue items, got %d", got)
	}
}

func TestPool_StopsOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())

	pool := NewPool(ctx, PoolParams[int]{
		Callback: func(_ int) error { return nil },
		Workers:  2,
	})
	pool.Run()
	cancel()

	done := make(chan struct{})
	go func() {
		pool.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("pool did not stop after context cancellation")
	}
}

func TestPool_OnErrorCalled(t *testing.T) {
	ctx := t.Context()

	expectedErr := errors.New("job failed")
	errCh := make(chan error, 1)
	pool := NewPool(ctx, PoolParams[int]{
		Callback: func(_ int) error {
			return expectedErr
		},
		Workers: 1,
	})
	returned := pool.OnError(func(err error) {
		errCh <- err
	})
	if returned != pool {
		t.Fatal("OnError did not return the pool instance")
	}
	pool.Run()

	pool.Queue() <- 1

	select {
	case err := <-errCh:
		if err != expectedErr {
			t.Errorf("expected %v, got %v", expectedErr, err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onError was not called after callback returned error")
	}
}

func TestPool_OnRecoveryCalled(t *testing.T) {
	ctx := t.Context()

	recovered := make(chan any, 1)
	pool := NewPool(ctx, PoolParams[int]{
		Callback: func(_ int) error {
			panic("unexpected failure")
		},
		Workers: 1,
	})
	returned := pool.OnRecovery(func(reason any) {
		recovered <- reason
	})
	if returned != pool {
		t.Fatal("OnRecovery did not return the pool instance")
	}
	pool.Run()

	pool.Queue() <- 1

	select {
	case reason := <-recovered:
		if reason != "unexpected failure" {
			t.Errorf("unexpected recovery value: %v", reason)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("onRecovery was not called after callback panicked")
	}
}

func TestPushNeverBlocksAndKeepsOrder(t *testing.T) {
	pool := NewTaskPool(context.Background(), 1)
	defer pool.Close()
	release := make(chan struct{})
	var mu sync.Mutex
	order := []int{}
	var done sync.WaitGroup
	done.Add(1)
	// Occupy the single worker so later tasks fill the queue and the backlog.
	if err := pool.Push(func() { defer done.Done(); <-release }); err != nil {
		t.Fatalf("Push: %v", err)
	}
	const count = 50
	pushed := make(chan struct{})
	go func() {
		for index := range count {
			done.Add(1)
			if err := pool.Push(func() {
				defer done.Done()
				mu.Lock()
				order = append(order, index)
				mu.Unlock()
			}); err != nil {
				t.Errorf("Push %d: %v", index, err)
			}
		}
		close(pushed)
	}()
	select {
	case <-pushed:
	case <-time.After(time.Second):
		t.Fatal("Push blocked while the worker was busy")
	}
	if pool.Backlog() == 0 {
		t.Fatal("no task waited in the backlog")
	}
	close(release)
	waitGroup(t, &done)
	mu.Lock()
	defer mu.Unlock()
	if len(order) != count {
		t.Fatalf("ran %d tasks, want %d", len(order), count)
	}
	for index, value := range order {
		if value != index {
			t.Fatalf("task order = %v, want push order", order)
		}
	}
	// The manager counts a task handed over after the queue accepts it.
	deadline := time.Now().Add(time.Second)
	for pool.Backlog() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("backlog = %d after draining", pool.Backlog())
		}
		time.Sleep(time.Millisecond)
	}
}

func TestPushRunsConcurrentlyAndSurvivesPanics(t *testing.T) {
	pool := NewTaskPool(context.Background(), 4)
	defer pool.Close()
	var reported sync.WaitGroup
	reported.Add(1)
	pool.OnError(func(error) { reported.Done() })
	var done sync.WaitGroup
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	for range 4 {
		done.Add(1)
		_ = pool.Push(func() {
			defer done.Done()
			started <- struct{}{}
			<-release
		})
	}
	for range 4 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("tasks did not run concurrently")
		}
	}
	close(release)
	done.Add(2)
	_ = pool.Push(func() { defer done.Done(); panic("task failure") })
	_ = pool.Push(func() { done.Done() })
	waitGroup(t, &done)
	waitGroup(t, &reported)
}

func TestCloseDrainsTheBacklog(t *testing.T) {
	pool := NewTaskPool(context.Background(), 1)
	release := make(chan struct{})
	var ran sync.WaitGroup
	ran.Add(1)
	_ = pool.Push(func() { defer ran.Done(); <-release })
	for range 10 {
		ran.Add(1)
		_ = pool.Push(func() { ran.Done() })
	}
	closed := make(chan struct{})
	go func() { pool.Close(); close(closed) }()
	close(release)
	waitGroup(t, &ran)
	<-closed
	pool.Wait()
	if err := pool.Push(func() {}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Push after Close = %v, want ErrClosed", err)
	}
}

func TestPushRejectsAfterTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	pool := NewTaskPool(ctx, 1)
	release := make(chan struct{})
	defer close(release)
	_ = pool.Push(func() { <-release })
	for range 5 {
		_ = pool.Push(func() {})
	}
	cancel()
	if err := pool.Push(func() {}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Push after cancel = %v, want ErrClosed", err)
	}
	pool.Close()
	pool.Close()
	deadline := time.Now().Add(time.Second)
	for pool.Backlog() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("backlog %d kept after the context ended", pool.Backlog())
		}
		time.Sleep(time.Millisecond)
	}
}

func waitGroup(t *testing.T, group *sync.WaitGroup) {
	t.Helper()
	finished := make(chan struct{})
	go func() { group.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("tasks did not finish")
	}
}
