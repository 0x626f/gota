package workers

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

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
	ctx, cancel := context.WithCancel(context.Background())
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
